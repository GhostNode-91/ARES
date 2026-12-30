package db

import (
	"database/sql"
	"errors"
	"time"
)

// ProxyPoolMax caps the operator-managed outbound proxy pool.
const ProxyPoolMax = 100

var (
	ErrProxyPoolFull      = errors.New("the proxy pool is full (100 proxies maximum)")
	ErrProxyPoolNotFound  = errors.New("proxy not found")
	ErrProxyPoolActive    = errors.New("the active proxy cannot be disabled or deleted; activate another proxy first")
	ErrProxyPoolDisabled  = errors.New("a disabled proxy cannot be activated")
	ErrProxyPoolDuplicate = errors.New("this proxy is already in the pool")
)

// PoolProxy is one saved outbound proxy. Address is the decrypted URL and is
// never serialized: callers show a masked form instead.
type PoolProxy struct {
	ID             int64
	Label          string
	Address        string
	Enabled        bool
	Active         bool
	LastCheckAt    *time.Time
	LastCheckOK    *bool
	LastCheckError string
	ExitIP         string
	CreatedAt      time.Time
}

const poolProxyCols = `id,label,COALESCE(address,''),enabled,active,last_check_at,last_check_ok,COALESCE(last_check_error,''),COALESCE(exit_ip,''),created_at`

func scanPoolProxy(sc interface{ Scan(...any) error }) (*PoolProxy, error) {
	var p PoolProxy
	var addr string
	if err := sc.Scan(&p.ID, &p.Label, &addr, &p.Enabled, &p.Active, &p.LastCheckAt, &p.LastCheckOK, &p.LastCheckError, &p.ExitIP, &p.CreatedAt); err != nil {
		return nil, err
	}
	plain, err := openSecret(colProxyAddr, addr)
	if err != nil {
		return nil, err
	}
	p.Address = plain
	return &p, nil
}

// ListProxies returns every saved proxy in creation order.
func (d *DB) ListProxies() ([]*PoolProxy, error) {
	rows, err := d.Query(`SELECT ` + poolProxyCols + ` FROM proxy_pool ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*PoolProxy{}
	for rows.Next() {
		p, err := scanPoolProxy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ProxyByID returns one saved proxy, or ErrProxyPoolNotFound.
func (d *DB) ProxyByID(id int64) (*PoolProxy, error) {
	p, err := scanPoolProxy(d.QueryRow(`SELECT `+poolProxyCols+` FROM proxy_pool WHERE id=$1`, id))
	if err == sql.ErrNoRows {
		return nil, ErrProxyPoolNotFound
	}
	return p, err
}

// AddProxy stores a proxy (disabled=false, active=false: adding never activates).
// The caller has already validated the address.
func (d *DB) AddProxy(label, address string) (int64, error) {
	existing, err := d.ListProxies()
	if err != nil {
		return 0, err
	}
	if len(existing) >= ProxyPoolMax {
		return 0, ErrProxyPoolFull
	}
	for _, p := range existing {
		if p.Address == address {
			return 0, ErrProxyPoolDuplicate
		}
	}
	sealed, err := sealSecret(colProxyAddr, address)
	if err != nil {
		return 0, err
	}
	var id int64
	err = d.QueryRow(`INSERT INTO proxy_pool(label,address,enabled,active) VALUES ($1,$2,true,false) RETURNING id`, label, sealed).Scan(&id)
	return id, err
}

// DeleteProxy removes a saved proxy. The active one is protected.
func (d *DB) DeleteProxy(id int64) error {
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var active bool
	if err := tx.QueryRow(`SELECT active FROM proxy_pool WHERE id=$1 FOR UPDATE`, id).Scan(&active); err != nil {
		if err == sql.ErrNoRows {
			return ErrProxyPoolNotFound
		}
		return err
	}
	if active {
		return ErrProxyPoolActive
	}
	if _, err := tx.Exec(`DELETE FROM proxy_pool WHERE id=$1`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// SetProxyEnabled turns one proxy on or off. The active one cannot be disabled.
func (d *DB) SetProxyEnabled(id int64, on bool) error {
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var active bool
	if err := tx.QueryRow(`SELECT active FROM proxy_pool WHERE id=$1 FOR UPDATE`, id).Scan(&active); err != nil {
		if err == sql.ErrNoRows {
			return ErrProxyPoolNotFound
		}
		return err
	}
	if !on && active {
		return ErrProxyPoolActive
	}
	if _, err := tx.Exec(`UPDATE proxy_pool SET enabled=$2 WHERE id=$1`, id, on); err != nil {
		return err
	}
	return tx.Commit()
}

// SetProxyActive makes one proxy the single active one. A disabled proxy cannot
// be activated.
func (d *DB) SetProxyActive(id int64) error {
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var enabled bool
	if err := tx.QueryRow(`SELECT enabled FROM proxy_pool WHERE id=$1 FOR UPDATE`, id).Scan(&enabled); err != nil {
		if err == sql.ErrNoRows {
			return ErrProxyPoolNotFound
		}
		return err
	}
	if !enabled {
		return ErrProxyPoolDisabled
	}
	if _, err := tx.Exec(`UPDATE proxy_pool SET active=false WHERE active`); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE proxy_pool SET active=true WHERE id=$1`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// ClearProxyActive drops the pool's active flag without touching any proxy row.
// Called when the operator types a proxy by hand in Settings.
func (d *DB) ClearProxyActive() error {
	_, err := d.Exec(`UPDATE proxy_pool SET active=false WHERE active`)
	return err
}

// RecordProxyCheck stores the outcome of one reachability check.
func (d *DB) RecordProxyCheck(id int64, ok bool, exitIP, errMsg string) error {
	_, err := d.Exec(`UPDATE proxy_pool SET last_check_at=now(), last_check_ok=$2, exit_ip=$3, last_check_error=$4 WHERE id=$1`,
		id, ok, exitIP, errMsg)
	return err
}
