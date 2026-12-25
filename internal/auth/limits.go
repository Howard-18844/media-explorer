package auth

import (
	"database/sql"
	"errors"
)

// Folders an account is limited to.

// ErrAdminLimit: an admin changes libraries, files and accounts, so limiting
// one would mean nothing.
var ErrAdminLimit = errors.New("auth: an admin sees every folder")

// Place is a folder below a media root; Rel "" is the whole root.
type Place struct{ Root, Rel string }

// Limits says what an account may see. Limited without folders sees nothing.
type Limits struct {
	Limited bool
	Folders []Place
}

// Folders are the ones account id is limited to, in order.
func (s *Service) Folders(id int64) ([]Place, error) {
	rows, err := s.DB.Query(`SELECT root, rel FROM account_folders WHERE user_id=? ORDER BY root, rel`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Place
	for rows.Next() {
		var p Place
		if err := rows.Scan(&p.Root, &p.Rel); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// User is the account with the number id, or ErrNoUser.
func (s *Service) User(id int64) (User, error) {
	u := User{ID: id}
	err := s.DB.QueryRow(`SELECT username, is_admin<>0, limited<>0 FROM users WHERE id=?`, id).Scan(&u.Username, &u.IsAdmin, &u.Limited)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNoUser
	}
	return u, err
}

// SetLimits replaces what account id may see.
func (s *Service) SetLimits(id int64, l Limits) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var admin bool
	err = tx.QueryRow(`SELECT is_admin<>0 FROM users WHERE id=?`, id).Scan(&admin)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoUser
	}
	if err != nil {
		return err
	}
	if admin && l.Limited {
		return ErrAdminLimit
	}
	if err := setLimits(tx, id, l); err != nil {
		return err
	}
	return tx.Commit()
}

func setLimits(tx *sql.Tx, id int64, l Limits) error {
	if _, err := tx.Exec(`UPDATE users SET limited=? WHERE id=?`, l.Limited, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM account_folders WHERE user_id=?`, id); err != nil {
		return err
	}
	if !l.Limited {
		return nil
	}
	for _, p := range l.Folders {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO account_folders(user_id, root, rel) VALUES(?,?,?)`, id, p.Root, p.Rel); err != nil {
			return err
		}
	}
	return nil
}
