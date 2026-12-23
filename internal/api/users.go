package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/davidho/media-explorer/internal/auth"
)

// Accounts. An admin adds, resets and deletes them; everybody changes their
// own password. No password is ever logged or sent back.

func (s *server) registerUsers(in *http.ServeMux) {
	admin := func(h http.HandlerFunc) http.Handler { return s.Auth.RequireAdmin(h) }
	in.Handle("GET /api/users", admin(s.listUsers))
	in.Handle("POST /api/users", admin(s.createUser))
	in.Handle("PUT /api/users/{id}/password", admin(s.resetPassword))
	in.Handle("DELETE /api/users/{id}", admin(s.deleteUser))
	in.HandleFunc("PUT /api/me/password", s.changePassword)
}

type account struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	IsAdmin  bool   `json:"isAdmin"`
	Me       bool   `json:"me,omitempty"`
}

func (s *server) userFail(w http.ResponseWriter, err error) {
	code := 0
	switch {
	case errors.Is(err, auth.ErrNoUser):
		code = http.StatusNotFound
	case errors.Is(err, auth.ErrTaken), errors.Is(err, auth.ErrSelf), errors.Is(err, auth.ErrLastAdmin):
		code = http.StatusConflict
	case errors.Is(err, auth.ErrOldPassword): // not 401: the session is fine
		code = http.StatusBadRequest
	default:
		s.authFail(w, err)
		return
	}
	writeErr(w, code, err.Error())
}

// signedOut drops what is kept in memory for an account that lost its
// sessions: the links it made for outside players and its rows of Home.
func (s *server) signedOut(user int64) {
	s.links.drop(user)
	s.zips.drop(user)
	s.home.mu.Lock()
	delete(s.home.made, user)
	s.home.mu.Unlock()
}

func (s *server) listUsers(w http.ResponseWriter, r *http.Request) {
	me, _ := auth.UserFrom(r.Context())
	users, err := s.Auth.Users()
	if err != nil {
		s.userFail(w, err)
		return
	}
	out := []account{}
	for _, u := range users {
		out = append(out, account{u.ID, u.Username, u.IsAdmin, u.ID == me.ID})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) createUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
		IsAdmin  bool   `json:"isAdmin"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	u, err := s.Auth.CreateUser(in.Username, in.Password, in.IsAdmin)
	if err != nil {
		s.userFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, account{ID: u.ID, Username: u.Username, IsAdmin: u.IsAdmin})
}

func accountID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not found")
		return 0, false
	}
	return id, true
}

func (s *server) resetPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := accountID(w, r)
	var in struct {
		Password string `json:"password"`
	}
	if !ok || !decodeBody(w, r, &in, true) {
		return
	}
	// Your own goes through PUT /api/me/password, which asks the current one.
	if me, _ := auth.UserFrom(r.Context()); me.ID == id {
		s.userFail(w, auth.ErrSelf)
		return
	}
	if err := s.Auth.ResetPassword(id, in.Password); err != nil {
		s.userFail(w, err)
		return
	}
	s.signedOut(id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) deleteUser(w http.ResponseWriter, r *http.Request) {
	id, ok := accountID(w, r)
	if !ok {
		return
	}
	me, _ := auth.UserFrom(r.Context())
	if err := s.Auth.DeleteUser(id, me.ID); err != nil {
		s.userFail(w, err)
		return
	}
	s.signedOut(id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Old      string `json:"old"`
		Password string `json:"password"`
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	me, _ := auth.UserFrom(r.Context())
	c, err := r.Cookie(auth.CookieName)
	if err == nil {
		err = s.Auth.ChangePassword(me, in.Old, in.Password, c.Value, clientIP(r))
	}
	if err != nil {
		s.userFail(w, err)
		return
	}
	s.links.drop(me.ID)
	s.zips.drop(me.ID)
	w.WriteHeader(http.StatusNoContent)
}
