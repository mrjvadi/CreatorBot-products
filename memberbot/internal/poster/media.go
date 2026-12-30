package poster

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
)

// Files are kept in memory for a short while. They outlive a start link
// (posterv1.CodeTTL), so a banner waiting for its person still has its file.
const (
	mediaTTL      = 20 * time.Minute
	mediaTotal    = 160 << 20
	mediaInstance = 48 << 20
)

type mediaKey struct{ instance, id string }

type blob struct {
	kind    string
	data    []byte
	got     map[int]bool
	done    bool
	expires time.Time
}

type mediaStore struct {
	mu    sync.Mutex
	items map[mediaKey]*blob
	now   func() time.Time
}

func newMediaStore(now func() time.Time) *mediaStore {
	return &mediaStore{items: map[mediaKey]*blob{}, now: now}
}

// sweep drops what expired and returns the bytes held in all and by instance.
func (m *mediaStore) sweep(instance string) (total, mine int) {
	now := m.now()
	for k, b := range m.items {
		if !now.Before(b.expires) {
			delete(m.items, k)
			continue
		}
		total += len(b.data)
		if k.instance == instance {
			mine += len(b.data)
		}
	}
	return total, mine
}

var errMediaFull = refuse(errorsv1.CodeResourceExhausted, posterv1.ReasonRateLimited, "too many files are waiting")

func errMisfit(why string) error { return errorsv1.New(errorsv1.CodeInvalidArgument, why) }

// put stores one chunk and says whether the file is whole and matches its id.
func (m *mediaStore) put(r posterv1.MediaRequest) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := mediaKey{r.Instance, r.ID}
	total, mine := m.sweep(r.Instance)
	b := m.items[key]
	if b != nil && b.done {
		b.expires = m.now().Add(mediaTTL)
		return true, nil
	}
	if b == nil {
		if total+r.Size > mediaTotal || mine+r.Size > mediaInstance {
			return false, errMediaFull
		}
		b = &blob{kind: r.Kind, data: make([]byte, r.Size), got: map[int]bool{}, expires: m.now().Add(mediaTTL)}
		m.items[key] = b
	}
	at := r.Seq * posterv1.ChunkSize
	if r.Size != len(b.data) || r.Kind != b.kind || len(r.Data) != min(posterv1.ChunkSize, len(b.data)-at) {
		delete(m.items, key)
		return false, errMisfit("the chunk does not fit the file")
	}
	copy(b.data[at:], r.Data)
	b.got[r.Seq] = true
	if len(b.got) < (len(b.data)+posterv1.ChunkSize-1)/posterv1.ChunkSize {
		return false, nil
	}
	sum := sha256.Sum256(b.data)
	if hex.EncodeToString(sum[:]) != r.ID {
		delete(m.items, key)
		return false, errMisfit("the file does not match its id")
	}
	b.done = true
	return true, nil
}

// get returns a whole file of this instance and keeps it a while longer.
func (m *mediaStore) get(instance string, md posterv1.Media) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sweep(instance)
	b := m.items[mediaKey{instance, md.ID}]
	if b == nil || !b.done || b.kind != md.Kind {
		return nil, refuse(errorsv1.CodeFailedPrecondition, posterv1.ReasonMediaMissing, "send the file again")
	}
	b.expires = m.now().Add(mediaTTL)
	return b.data, nil
}

// Media takes one chunk of a file.
func (s *Service) Media(ctx context.Context, r posterv1.MediaRequest) (posterv1.MediaReply, error) {
	if err := r.Validate(); err != nil {
		return posterv1.MediaReply{}, invalid(err)
	}
	if err := s.authenticate(ctx, r.Auth); err != nil {
		return posterv1.MediaReply{}, err
	}
	done, err := s.media.put(r)
	return posterv1.MediaReply{Complete: done}, err
}
