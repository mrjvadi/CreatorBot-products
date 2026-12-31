package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/vpn/internal/hostline"
)

// maxHosts bounds the hosts of one inbound.
const maxHosts = 50

// ConfigHost is a stored host and the inbound it belongs to.
type ConfigHost struct {
	ConfigID int
	Inbound  string
	hostline.Host
}

func scanHost(r pgx.CollectableRow) (ConfigHost, error) {
	var h ConfigHost
	var id int64
	var enabled bool
	var remark string
	var data []byte
	var display bool
	if err := r.Scan(&h.ConfigID, &h.Inbound, &id, &enabled, &remark, &data, &display); err != nil {
		return h, err
	}
	if err := json.Unmarshal(data, &h.Host); err != nil {
		return h, err
	}
	h.ID, h.Enabled, h.Remark, h.Display = id, enabled, remark, display || h.Display
	if h.Display {
		h.Host = h.Host.Normalized()
		h.ID, h.Enabled, h.Remark = id, enabled, remark
	}
	for _, l := range []*[]string{&h.Address, &h.SNI, &h.HostHeader, &h.ALPN, &h.Status} {
		if *l == nil {
			*l = []string{}
		}
	}
	return h, nil
}

func (s *Store) queryHosts(ctx context.Context, where string, args ...any) ([]ConfigHost, error) {
	rows, err := s.pool.Query(ctx, `select config_id, inbound, id, enabled, remark, data, display from config_hosts `+where+
		` order by config_id, inbound, sort, id`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanHost)
}

// HostKey names the hosts of one inbound of a config.
type HostKey struct {
	ConfigID int
	Inbound  string
}

// HostCounts is how many hosts each inbound has.
func (s *Store) HostCounts(ctx context.Context) (map[HostKey]int, error) {
	rows, err := s.pool.Query(ctx, `select config_id, inbound, count(*) from config_hosts group by config_id, inbound`)
	if err != nil {
		return nil, wrap("host counts", err)
	}
	defer rows.Close()
	out := map[HostKey]int{}
	for rows.Next() {
		var k HostKey
		var n int
		if err := rows.Scan(&k.ConfigID, &k.Inbound, &n); err != nil {
			return nil, wrap("host counts", err)
		}
		out[k] = n
	}
	return out, wrap("host counts", rows.Err())
}

// ConfigHosts lists the hosts of a config, in order.
func (s *Store) ConfigHosts(ctx context.Context, configID int) ([]ConfigHost, error) {
	out, err := s.queryHosts(ctx, "where config_id = $1", configID)
	return out, wrap("config hosts", err)
}

// ServiceHosts are the inbounds of a service's configs with their hosts, when
// at least one host is on; otherwise nil, and the panel's own lines are used.
func (s *Store) ServiceHosts(ctx context.Context, serviceID int64) ([]hostline.Inbound, error) {
	list, err := s.queryHosts(ctx, `where config_id in (select config_id from service_configs where service_id = $1)`, serviceID)
	if err != nil {
		return nil, wrap("service hosts", err)
	}
	on := false
	for _, h := range list {
		on = on || h.Enabled
	}
	if !on {
		return nil, nil
	}
	configs, err := s.ServiceConfigs(ctx, serviceID)
	if err != nil {
		return nil, err
	}
	out := []hostline.Inbound{}
	for _, c := range configs {
		for _, in := range c.Listeners() {
			got := hostline.Inbound{Protocol: in.Protocol, Network: in.Network, Security: in.Security, Path: in.Path, Port: in.Port}
			for _, h := range list {
				if h.ConfigID == c.ID && h.Inbound == in.Key {
					got.Hosts = append(got.Hosts, h.Host)
				}
			}
			out = append(out, got)
		}
	}
	return out, nil
}

func hostData(h hostline.Host) ([]byte, error) {
	h.ID, h.Remark, h.Enabled = 0, "", false
	return json.Marshal(h)
}

// SaveConfigHost adds a host (h.ID 0, at the end) or replaces the one h.ID
// names, and returns its id.
func (s *Store) SaveConfigHost(ctx context.Context, h ConfigHost) (int64, error) {
	h.Host = h.Host.Normalized()
	data, err := hostData(h.Host)
	if err != nil {
		return 0, wrap("save host", err)
	}
	var id int64
	if h.ID == 0 {
		err = s.pool.QueryRow(ctx, `insert into config_hosts (config_id, inbound, sort, enabled, remark, data, display)
			select $1, $2, coalesce(max(sort) + 1, 0), $3, $4, $5, $7 from config_hosts where config_id = $1 and inbound = $2
			having count(*) < $6 returning id`, h.ConfigID, h.Inbound, h.Enabled, h.Remark, data, maxHosts, h.Display).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, wrap("save host: too many hosts", ErrInvalid)
		}
		return id, wrap("save host", err)
	}
	// A display host never becomes a real one, nor the reverse (LAW-BOT-VPN-09).
	err = s.pool.QueryRow(ctx, `update config_hosts set enabled = $3, remark = $4, data = $5, updated_at = now()
		where config_id = $1 and id = $2 and display = $6 returning id`,
		h.ConfigID, h.ID, h.Enabled, h.Remark, data, h.Display).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, wrap("save host: display kind cannot change", ErrInvalid)
	}
	return id, wrap("save host", err)
}

// DeleteConfigHost removes a host.
func (s *Store) DeleteConfigHost(ctx context.Context, configID int, id int64) error {
	tag, err := s.pool.Exec(ctx, `delete from config_hosts where config_id = $1 and id = $2`, configID, id)
	if err == nil && tag.RowsAffected() == 0 {
		return wrap("delete host", pgx.ErrNoRows)
	}
	return wrap("delete host", err)
}

// OrderConfigHosts puts the hosts of one inbound in the order of ids, which
// must name all of them (ErrConflict when they changed meanwhile).
func (s *Store) OrderConfigHosts(ctx context.Context, configID int, inbound string, ids []int64) error {
	return s.inTx(ctx, "order hosts", func(tx pgx.Tx) error {
		var named, all int
		err := tx.QueryRow(ctx, `select count(*) filter (where id = any($3)), count(*) from config_hosts
			where config_id = $1 and inbound = $2`, configID, inbound, ids).Scan(&named, &all)
		if err != nil {
			return err
		}
		if named != all || len(ids) != all {
			return ErrConflict
		}
		_, err = tx.Exec(ctx, `update config_hosts h set sort = o.n - 1 from unnest($2::bigint[]) with ordinality o(id, n)
			where h.config_id = $1 and h.id = o.id`, configID, ids)
		return err
	})
}
