package auth

import (
	"errors"
	"testing"
)

func TestAccounts(t *testing.T) {
	s, _, _ := newSvc(t)
	token, _, admin, err := s.CreateFirstAdmin("boss", "first-password")
	if err != nil {
		t.Fatal(err)
	}
	u, err := s.CreateUser("kid", "kid-password", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateUser("kid", "kid-password", false); !errors.Is(err, ErrTaken) {
		t.Fatalf("twice: %v", err)
	}
	if _, err := s.CreateUser("short", "1234567", false); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("weak: %v", err)
	}
	if err := s.DeleteUser(admin.ID, admin.ID); !errors.Is(err, ErrSelf) {
		t.Fatalf("self: %v", err)
	}
	if err := s.DeleteUser(admin.ID, u.ID); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("last admin: %v", err)
	}

	other, _, _, err := s.Login("boss", "first-password", "ip")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ChangePassword(admin, "wrong-password", "second-password", token, "ip"); !errors.Is(err, ErrOldPassword) {
		t.Fatalf("wrong old: %v", err)
	}
	if err := s.ChangePassword(admin, "first-password", "second-password", token, "ip"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CSRF(token); err != nil {
		t.Fatalf("this session stays: %v", err)
	}
	if _, err := s.CSRF(other); !errors.Is(err, ErrNoSession) {
		t.Fatalf("others end: %v", err)
	}

	kid, _, _, err := s.Login("kid", "kid-password", "ip")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ResetPassword(u.ID, "new-password"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CSRF(kid); !errors.Is(err, ErrNoSession) {
		t.Fatalf("a reset signs out: %v", err)
	}
	if _, err := s.DB.Exec(`INSERT INTO user_settings(user_id, key, value) VALUES(?, 'sound', '{}')`, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`INSERT INTO subtitle_added(root, rel, name, format, body, user_id, at) VALUES('M','a.mp3','a.srt','srt','x',?,1)`, u.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(u.ID, admin.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM user_settings WHERE user_id=?`, u.ID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("settings left: %d %v", n, err)
	}
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM subtitle_added WHERE user_id=0`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("an added subtitle file is everybody's and stays: %d %v", n, err)
	}
	if list, err := s.Users(); err != nil || len(list) != 1 {
		t.Fatalf("%v %v", list, err)
	}
}
