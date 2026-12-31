package db

import "strings"

// TaskPreflight is one target's automatic pre-flight verdict: "alive" when at
// least one probed port answered, "dead" when none of its declared ports did,
// "unverified" when it was probed on the default port list only and none answered.
type TaskPreflight struct {
	Host      string `json:"host"`
	Status    string `json:"status"`
	OpenPorts []int  `json:"open_ports"`
	Detail    string `json:"detail,omitempty"`
}

// SaveTaskPreflight stores the pre-flight verdicts of one task (last check wins).
func (d *DB) SaveTaskPreflight(taskID int64, rows []TaskPreflight) error {
	if taskID <= 0 || len(rows) == 0 {
		return nil
	}
	for _, r := range rows {
		if r.Host == "" || r.Status == "" {
			continue
		}
		ports := r.OpenPorts
		if ports == nil {
			ports = []int{}
		}
		if _, err := d.Exec(`
INSERT INTO task_preflight(task_id, host, status, open_ports, detail, checked_at)
VALUES ($1,$2,$3,$4,$5,now())
ON CONFLICT (task_id, host) DO UPDATE SET status=EXCLUDED.status, open_ports=EXCLUDED.open_ports,
    detail=EXCLUDED.detail, checked_at=now()`, taskID, r.Host, r.Status, ports, r.Detail); err != nil {
			return err
		}
	}
	return nil
}

// TaskPreflight returns the stored pre-flight verdicts of one task.
func (d *DB) TaskPreflight(taskID int64) ([]TaskPreflight, error) {
	rows, err := d.Query(`SELECT host, status, open_ports, detail FROM task_preflight WHERE task_id=$1 ORDER BY host`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TaskPreflight{}
	for rows.Next() {
		var r TaskPreflight
		if err := rows.Scan(&r.Host, &r.Status, &r.OpenPorts, &r.Detail); err != nil {
			return nil, err
		}
		if r.OpenPorts == nil {
			r.OpenPorts = []int{}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DeleteTaskScopeHosts removes the scope rows that point at exactly one dead
// host: an exact ip row (/32 or /128) or an exact subdomain row. Wider rows (a
// root_domain, a CIDR, a company) stay: one dead host does not prove the whole
// range is dead.
func (d *DB) DeleteTaskScopeHosts(taskID int64, hosts []string) (int64, error) {
	if taskID <= 0 || len(hosts) == 0 {
		return 0, nil
	}
	var removed int64
	for _, host := range hosts {
		host = strings.ToLower(strings.TrimSpace(host))
		if host == "" {
			continue
		}
		if cidr := ipToHostCIDR(host); cidr != "" {
			res, err := d.Exec(`DELETE FROM task_scope WHERE task_id=$1 AND kind='ip' AND net=$2::cidr`, taskID, cidr)
			if err != nil {
				return removed, err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				removed += n
			}
		}
		res, err := d.Exec(`DELETE FROM task_scope WHERE task_id=$1 AND kind='subdomain' AND lower(domain)=$2`, taskID, host)
		if err != nil {
			return removed, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			removed += n
		}
	}
	return removed, nil
}
