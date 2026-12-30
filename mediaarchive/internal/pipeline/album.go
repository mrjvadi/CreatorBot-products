package pipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"

	"github.com/mrjvadi/mediaarchive/internal/store"
	"github.com/mrjvadi/mediaarchive/internal/tg"
)

// maxAlbum is Telegram's album size; a forward carries them in one call.
const maxAlbum = 10

// MergeAlbums folds the files of one album (same non-empty GroupID) into one
// file led by the lowest message id: its AlbumIDs lists every member, its
// fingerprint covers all of them, and it keeps the first caption found. Files
// without an album pass through. Input order is not important; the result is
// ordered by lead message id.
func MergeAlbums(files []store.PostFile) []store.PostFile {
	sorted := append([]store.PostFile(nil), files...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].MsgID < sorted[j].MsgID })
	var out []store.PostFile
	lead := map[string]int{} // group id -> index in out
	for _, f := range sorted {
		i, seen := lead[f.GroupID]
		if f.GroupID == "" || !seen {
			if f.GroupID != "" {
				lead[f.GroupID] = len(out)
				f.AlbumIDs = []int64{f.MsgID}
			}
			out = append(out, f)
			continue
		}
		foldFile(&out[i], f)
	}
	for i := range out {
		if len(out[i].AlbumIDs) == 1 {
			out[i].AlbumIDs = nil // an album of one is a single file
		}
	}
	return out
}

// albumFingerprint chains the members' fingerprints into one id for the set.
func albumFingerprint(acc, next string) string {
	if !strings.HasPrefix(acc, "a:") {
		acc = "a:" + acc
	}
	sum := sha256.Sum256([]byte(acc + "|" + next))
	return "a:" + hex.EncodeToString(sum[:16])
}

// ClassifyPage classifies a page of source posts, folding the posts of one
// album into the post of its lowest message id. An album that straddles two
// pages is folded per page.
func ClassifyPage(handle string, msgs []tg.Message) []store.Post {
	sort.SliceStable(msgs, func(i, j int) bool { return msgs[i].ID < msgs[j].ID })
	byGroup := map[string]int{} // group id -> index in out
	var out []store.Post
	for _, m := range msgs {
		p := Classify(handle, m)
		i, seen := byGroup[m.GroupedID]
		if p.File == nil || m.GroupedID == "" || !seen {
			if p.File != nil && m.GroupedID != "" {
				byGroup[m.GroupedID] = len(out)
				p.File.AlbumIDs = []int64{int64(m.ID)}
			}
			out = append(out, p)
			continue
		}
		foldPost(&out[i], p)
	}
	for i := range out {
		if f := out[i].File; f != nil && len(f.AlbumIDs) == 1 {
			f.AlbumIDs = nil
		}
	}
	return out
}

func foldPost(lead *store.Post, member store.Post) {
	foldFile(lead.File, *member.File)
	if lead.Text == "" {
		lead.Text = member.Text
	}
}

// foldFile adds one album member to the lead file.
func foldFile(lead *store.PostFile, member store.PostFile) {
	if len(lead.AlbumIDs) >= maxAlbum {
		return
	}
	lead.AlbumIDs = append(lead.AlbumIDs, member.MsgID)
	lead.Fingerprint = albumFingerprint(lead.Fingerprint, member.Fingerprint)
	lead.NoForwards = lead.NoForwards || member.NoForwards
	if lead.Caption == "" {
		lead.Caption = member.Caption
	}
}

// splitEdge separates the album that touches one end of a page from the rest:
// the newest end (highest id) or the oldest end (lowest id). The album may
// continue beyond the page, so the caller decides whether to commit it now.
// A message without an album at that end gives no held messages.
func splitEdge(msgs []tg.Message, newestEnd bool) (keep, held []tg.Message) {
	if len(msgs) == 0 {
		return nil, nil
	}
	edge := msgs[0]
	for _, m := range msgs {
		if (newestEnd && m.ID > edge.ID) || (!newestEnd && m.ID < edge.ID) {
			edge = m
		}
	}
	if edge.GroupedID == "" {
		return msgs, nil
	}
	for _, m := range msgs {
		if m.GroupedID == edge.GroupedID {
			held = append(held, m)
		} else {
			keep = append(keep, m)
		}
	}
	return keep, held
}

// heldAlbum is what the last poll saw of an album at the newest end.
type heldAlbum struct {
	group   string
	members int
}

// holdNewest keeps back the album at the newest end of a read: more members
// may still arrive. It is committed once a later poll finds the same members
// and nothing new.
func (w *Worker) holdNewest(sourceID int64, msgs []tg.Message) []tg.Message {
	keep, held := splitEdge(msgs, true)
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(held) == 0 {
		delete(w.held, sourceID)
		return msgs
	}
	now := heldAlbum{group: held[0].GroupedID, members: len(held)}
	if w.held[sourceID] == now {
		delete(w.held, sourceID)
		return msgs
	}
	w.held[sourceID] = now
	return keep
}
