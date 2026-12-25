package auth

import (
	"database/sql"
	"errors"
	"strconv"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// Accounts beside the first admin.

var (
	ErrNoUser      = errors.New("auth: no such account")
	ErrTaken       = errors.New("auth: that name is taken")
	ErrSelf        = errors.New("auth: not on your own account")
	ErrLastAdmin   = errors.New("auth: the last admin stays")
	ErrOldPassword = errors.New("auth: the current password is wrong")
)

// Users lists the accounts by name.
func (s *Service) Users() ([]User, error) {
	rows, err := s.DB.Query(`SELECT id, username, is_admin, limited FROM users ORDER BY username COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		var u User
		var admin int
		if err := rows.Scan(&u.ID, &u.Username, &admin, &u.Limited); err != nil {
			return nil, err
		}
		u.IsAdmin = admin != 0
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Service) hash(password string) (string, error) {
	if err := checkPassword(password); err != nil {
		return "", err
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), s.cost())
	return string(h), err
}

// CreateUser adds an account that sees every folder.
func (s *Service) CreateUser(username, password string, admin bool) (User, error) {
	return s.CreateLimited(username, password, admin, Limits{})
}

// CreateLimited adds an account with what it may see.
func (s *Service) CreateLimited(username, password string, admin bool, l Limits) (User, error) {
	if admin && l.Limited {
		return User{}, ErrAdminLimit
	}
	username, err := normUsername(username)
	if err != nil {
		return User{}, err
	}
	hash, err := s.hash(password)
	if err != nil {
		return User{}, err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO users(username, pass_hash, is_admin, created_at) VALUES(?,?,?,?)`,
		username, hash, admin, s.now().Unix())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return User{}, ErrTaken
		}
		return User{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return User{}, err
	}
	if err := setLimits(tx, id, l); err != nil {
		return User{}, err
	}
	return User{ID: id, Username: username, IsAdmin: admin, Limited: l.Limited}, tx.Commit()
}

// ResetPassword sets another account's password and signs it out everywhere.
func (s *Service) ResetPassword(id int64, password string) error {
	hash, err := s.hash(password)
	if err != nil {
		return err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE users SET pass_hash=? WHERE id=?`, hash, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNoUser)
	}
	if _, err := tx.Exec(`DELETE FROM sessions WHERE user_id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// ChangePassword sets a user's own password, which takes the current one, and
// ends every session but keep (a session token). Wrong tries are throttled as
// those of signing in are.
func (s *Service) ChangePassword(u User, old, password, keep, ip string) error {
	hash, err := s.hash(password)
	if err != nil {
		return err
	}
	ukey, ikey := "u:"+strconv.FormatInt(u.ID, 10), "i:"+ip
	at, throttled := s.reserve(ukey, ikey)
	if throttled {
		return ErrThrottled
	}
	var current string
	if err := s.DB.QueryRow(`SELECT pass_hash FROM users WHERE id=?`, u.ID).Scan(&current); err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(current), []byte(old)) != nil {
		return ErrOldPassword
	}
	s.release(ikey, at)
	s.clearFailures(ukey)
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE users SET pass_hash=? WHERE id=?`, hash, u.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM sessions WHERE user_id=? AND token_hash<>?`, u.ID, hashToken(keep)); err != nil {
		return err
	}
	return tx.Commit()
}

// sharedTables hold what everybody sees: user_id only says who put it there.
// Their rows stay, owned by nobody (0 is never an account).
var sharedTables = map[string]bool{"subtitle_added": true, "subtitle_links": true}

// DeleteUser removes an account with everything kept for it: every table with
// a user_id column, so a later table is not forgotten and a new account that
// gets the same number starts empty. by is who asks.
func (s *Service) DeleteUser(id, by int64) error {
	if id == by {
		return ErrSelf
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var admin, others int
	err = tx.QueryRow(`SELECT is_admin, (SELECT COUNT(*) FROM users WHERE is_admin<>0 AND id<>?1) FROM users WHERE id=?1`, id).Scan(&admin, &others)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoUser
	}
	if err != nil {
		return err
	}
	if admin != 0 && others == 0 {
		return ErrLastAdmin
	}
	rows, err := tx.Query(`SELECT m.name FROM sqlite_master m JOIN pragma_table_info(m.name) p
		WHERE m.type='table' AND p.name='user_id'`)
	if err != nil {
		return err
	}
	var tables []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			rows.Close()
			return err
		}
		tables = append(tables, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, t := range tables {
		q := `DELETE FROM "` + t + `" WHERE user_id=?`
		if sharedTables[t] {
			q = `UPDATE "` + t + `" SET user_id=0 WHERE user_id=?`
		}
		if _, err := tx.Exec(q, id); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM users WHERE id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}
