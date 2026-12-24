package history

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Removing a phone from Pinky: the store forgets the phone's record and
// settings, remembers that the person removed it (so a phone that a driver
// keeps listing by itself, over the network, stays off the list until the
// person adds it back), and, when the person asks, deletes its history.

// deviceTables are the tables that hold a phone's record and settings, with
// the column that names the phone. Its history (tasks and what hangs off
// them) is not here: DeleteDeviceHistory deletes that.
var deviceTables = []struct{ table, column string }{
	{"devices", "id"},
	{"device_settings", "device_id"},
	{"device_connections", "device_id"},
	{"paused_devices", "device_id"},
	{"traffic_devices", "device_id"},
	{"traffic_blocklist", "device_id"},
}

// ForgetDevice deletes the phone's record and its settings: whether agents
// work on its background display, and how Pinky connects to it. Its
// history stays.
func (s *Store) ForgetDevice(ctx context.Context, deviceID string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, t := range deviceTables {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+t.table+` WHERE `+t.column+` = ?`, deviceID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SetDeviceRemoved records that the person removed the phone from Pinky,
// or, with removed false, that they added it back.
func (s *Store) SetDeviceRemoved(ctx context.Context, deviceID string, removed bool) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !removed {
		_, err := s.db.ExecContext(ctx, `DELETE FROM removed_devices WHERE device_id = ?`, deviceID)
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO removed_devices (device_id, removed_at) VALUES (?, ?)
		ON CONFLICT(device_id) DO UPDATE SET removed_at=excluded.removed_at`, deviceID, ms(time.Now()))
	return err
}

// SetDevicePaused records that the person paused Pinky's connection to the
// phone, or, with paused false, that they resumed it.
func (s *Store) SetDevicePaused(ctx context.Context, deviceID string, paused bool) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !paused {
		_, err := s.db.ExecContext(ctx, `DELETE FROM paused_devices WHERE device_id = ?`, deviceID)
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO paused_devices (device_id, paused_at) VALUES (?, ?)
		ON CONFLICT(device_id) DO UPDATE SET paused_at=excluded.paused_at`, deviceID, ms(time.Now()))
	return err
}

// PausedDevices returns the phones the person paused and has not resumed.
func (s *Store) PausedDevices(ctx context.Context) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.strings(ctx, `SELECT device_id FROM paused_devices ORDER BY paused_at, device_id`)
}

// RemovedDevices returns the phones the person removed and has not added
// back.
func (s *Store) RemovedDevices(ctx context.Context) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.strings(ctx, `SELECT device_id FROM removed_devices ORDER BY removed_at, device_id`)
}

// DeviceIDs returns the phones Pinky has seen and the person has not
// removed: those it opened, and those listed on a cable.
func (s *Store) DeviceIDs(ctx context.Context) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.strings(ctx, `SELECT id FROM devices WHERE id NOT IN (SELECT device_id FROM removed_devices) ORDER BY id`)
}

// SeenDevices returns the records of the phones Pinky has seen and the
// person has not removed, by id.
func (s *Store) SeenDevices(ctx context.Context) ([]Device, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `SELECT id, platform, name, model, os_version, backend, pairing_ref, last_seen, connection, virtual
		FROM devices WHERE id NOT IN (SELECT device_id FROM removed_devices) ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		var d Device
		var seen int64
		if err := rows.Scan(&d.ID, &d.Platform, &d.Name, &d.Model, &d.OSVersion, &d.Backend, &d.PairingRef, &seen,
			&d.Connection, &d.Virtual); err != nil {
			return nil, err
		}
		d.LastSeen = fromMS(seen)
		out = append(out, d)
	}
	return out, rows.Err()
}

// SeenDevicesAt records that Pinky had the phones at at: one disconnected
// then, or Pinky quit while they were connected. A phone without a record
// gets none.
func (s *Store) SeenDevicesAt(ctx context.Context, ids []string, at time.Time) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, id := range ids {
		if _, err := s.db.ExecContext(ctx, `UPDATE devices SET last_seen = ? WHERE id = ?`, ms(at), id); err != nil {
			return err
		}
	}
	return nil
}

// column is a column added to a table after the table's first version.
type column struct{ name, def string }

// addColumns adds the columns table lacks. A column is added only when it
// is missing, not by the version: an older Pinky opening the database since
// sets the version back but keeps the columns.
func addColumns(db *sql.DB, table string, columns []column) error {
	have := map[string]bool{}
	rows, err := db.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return err
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		have[name] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, c := range columns {
		if have[c.name] {
			continue
		}
		if _, err := db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + c.name + ` ` + c.def); err != nil {
			return fmt.Errorf("%s.%s: %w", table, c.name, err)
		}
	}
	return nil
}

// addDeviceColumns adds the devices table's columns that came after it
// (version 10: connection and virtual) to a database from before them,
// and marks the records of virtual phones among those saved without the
// virtual column (virtualID). The caller opens the database.
func addDeviceColumns(db *sql.DB) error {
	if err := addColumns(db, "devices", []column{
		{"connection", "TEXT NOT NULL DEFAULT ''"},
		{"virtual", "INTEGER NOT NULL DEFAULT 0"},
	}); err != nil {
		return err
	}
	// Every time, not only when the column is new: an older Pinky that
	// opened the database since saved the phones it saw without it.
	rows, err := db.Query(`SELECT id, platform FROM devices WHERE virtual = 0`)
	if err != nil {
		return err
	}
	var virtual []string
	for rows.Next() {
		var id, platform string
		if err := rows.Scan(&id, &platform); err != nil {
			rows.Close()
			return err
		}
		if virtualID(platform, id) {
			virtual = append(virtual, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range virtual {
		if _, err := db.Exec(`UPDATE devices SET virtual = 1 WHERE id = ?`, id); err != nil {
			return err
		}
	}
	return nil
}

// virtualID reports whether a record saved without the virtual column is
// a virtual phone's, by its id as the drivers give it: an Android
// emulator's is its adb serial, "emulator-" and the console port
// (internal/driver/android, emulatorSerial), and an iOS Simulator's its
// UDID, a UUID, which a real iPhone's or iPad's never is (40 hex digits,
// or 8 and 16 joined by a dash).
func virtualID(platform, id string) bool {
	switch platform {
	case "android":
		port, ok := strings.CutPrefix(id, "emulator-")
		if !ok || port == "" {
			return false
		}
		for _, r := range port {
			if r < '0' || r > '9' {
				return false
			}
		}
		return true
	case "ios":
		return uuidRE.MatchString(id)
	}
	return false
}

var uuidRE = regexp.MustCompile(`^[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}$`)

// DeleteDeviceHistory deletes the phone's tasks that started before
// before, with their steps, approvals, screenshots and recordings, and the
// sessions that used the phone, ended and have no task left. A screenshot
// another phone's step still shows stays.
func (s *Store) DeleteDeviceHistory(ctx context.Context, deviceID string, before time.Time) (Pruned, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out Pruned
	ids, err := s.strings(ctx, `SELECT id FROM tasks WHERE device_id = ? AND started_at < ?`, deviceID, ms(before))
	if err != nil {
		return out, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	candidates, files, err := s.dropTasks(ctx, tx, ids, &out)
	if err != nil {
		return out, err
	}
	media, err := s.dropMedia(ctx, tx, candidates, &out)
	if err != nil {
		return out, err
	}
	files = append(files, media...)
	res, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE ended_at != 0
		AND id NOT IN (SELECT session_id FROM tasks)
		AND EXISTS (SELECT 1 FROM json_each(sessions.devices) WHERE json_each.value = ?)`, deviceID)
	if err != nil {
		return out, err
	}
	n, _ := res.RowsAffected()
	out.Sessions = int(n)
	if err := tx.Commit(); err != nil {
		return out, err
	}
	return out, s.removeDropped(ctx, files)
}
