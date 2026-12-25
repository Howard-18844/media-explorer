package api

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/davidho/media-explorer/internal/auth"
)

// Accounts. An admin adds, resets and deletes them; everybody changes their
// own password. No password is ever logged or sent back.

func (s *server) registerUsers(in *http.ServeMux) {
	admin := func(h http.HandlerFunc) http.Handler { return s.Auth.RequireAdmin(h) }
	in.Handle("GET /api/users", admin(s.listUsers))
	in.Handle("POST /api/users", admin(s.createUser))
	in.Handle("PUT /api/users/{id}/password", admin(s.resetPassword))
	in.Handle("PUT /api/users/{id}/folders", admin(s.putLimits))
	in.Handle("DELETE /api/users/{id}", admin(s.deleteUser))
	in.HandleFunc("PUT /api/me/password", s.changePassword)
	in.Handle("DELETE /api/users/{id}/otp", admin(s.removeOTP))
	in.HandleFunc("POST /api/me/otp/start", s.startOTP)
	in.HandleFunc("POST /api/me/otp/confirm", s.confirmOTP)
	in.HandleFunc("POST /api/me/otp/off", s.offOTP)
	in.HandleFunc("POST /api/me/otp/codes", s.spareCodes)
}

type account struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	IsAdmin  bool   `json:"isAdmin"`
	Me       bool   `json:"me,omitempty"`
	// Limited: it sees only Folders.
	Limited bool            `json:"limited"`
	Folders []accountFolder `json:"folders"`
	OTP     bool            `json:"otp"` // two-step login is on
}

type accountFolder struct {
	Path    string `json:"path"`
	Missing bool   `json:"missing,omitempty"` // no such folder now
}

// again is what an admin types once more before making an admin, resetting
// one's password, deleting one or turning two-step login off: a stolen session alone must not
// get that far.
type again struct {
	CurrentPassword string `json:"currentPassword"`
	CurrentCode     string `json:"currentCode"`
}

func (s *server) reauth(w http.ResponseWriter, r *http.Request, a again) bool {
	me, _ := auth.UserFrom(r.Context())
	if err := s.Auth.Reauth(me, a.CurrentPassword, a.CurrentCode, clientIP(r)); err != nil {
		s.userFail(w, err)
		return false
	}
	return true
}

// asAccount is u as the settings show it.
func (s *server) asAccount(u auth.User, me int64) (account, error) {
	a := account{ID: u.ID, Username: u.Username, IsAdmin: u.IsAdmin, Me: u.ID == me, Limited: u.Limited, Folders: []accountFolder{}}
	on, _, err := s.Auth.OTPState(u.ID)
	if err != nil {
		return a, err
	}
	a.OTP = on
	list, err := s.Auth.Folders(u.ID)
	for _, p := range list {
		a.Folders = append(a.Folders, accountFolder{join(p.Root, p.Rel), !s.isFolder(p)})
	}
	return a, err
}

func (s *server) isFolder(p auth.Place) bool {
	_, rel, code, _ := s.resolveDir(join(p.Root, p.Rel))
	return code == 0 && rel == p.Rel
}

const maxLimitFolders = 200

// limitsOf checks the folders sent for an account. Those in had, which it has
// already, may be gone for now.
func (s *server) limitsOf(limited bool, paths []string, had []auth.Place) (auth.Limits, string) {
	l := auth.Limits{Limited: limited}
	if !limited {
		return l, ""
	}
	if len(paths) == 0 {
		return l, "choose at least one folder"
	}
	if len(paths) > maxLimitFolders {
		return l, "too many folders: choose the ones above them"
	}
	for _, path := range paths {
		root, rel, _ := strings.Cut(path, "/")
		p := auth.Place{Root: root, Rel: rel}
		if !slices.Contains(had, p) && !s.isFolder(p) {
			return l, "no such folder: " + path
		}
		l.Folders = append(l.Folders, p)
	}
	return l, ""
}

// putLimits changes which folders an account sees.
func (s *server) putLimits(w http.ResponseWriter, r *http.Request) {
	id, ok := accountID(w, r)
	var in struct {
		Limited bool     `json:"limited"`
		Folders []string `json:"folders"`
	}
	if !ok || !decodeBody(w, r, &in, true) {
		return
	}
	had, err := s.Auth.Folders(id)
	if err != nil {
		s.userFail(w, err)
		return
	}
	l, msg := s.limitsOf(in.Limited, in.Folders, had)
	if msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	if err := s.Auth.SetLimits(id, l); err != nil {
		s.userFail(w, err)
		return
	}
	s.shared.limits.Add(1)
	s.signedOut(id) // it stays signed in; links and Home are made again
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) userFail(w http.ResponseWriter, err error) {
	code := 0
	switch {
	case errors.Is(err, auth.ErrNoUser):
		code = http.StatusNotFound
	case errors.Is(err, auth.ErrTaken), errors.Is(err, auth.ErrSelf), errors.Is(err, auth.ErrAdminLimit), errors.Is(err, auth.ErrLastAdmin):
		code = http.StatusConflict
	case errors.Is(err, auth.ErrOTPOn), errors.Is(err, auth.ErrOTPOff):
		code = http.StatusConflict
	case errors.Is(err, auth.ErrOldPassword), errors.Is(err, auth.ErrWrongCode), errors.Is(err, auth.ErrCodeNeeded): // not 401: the session is fine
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
	defer s.sessionsEnded()
	s.links.drop(user)
	s.zips.drop(user)
	s.drawn.drop(user)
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
		a, err := s.asAccount(u, me.ID)
		if err != nil {
			s.userFail(w, err)
			return
		}
		out = append(out, a)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) createUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string   `json:"username"`
		Password string   `json:"password"`
		IsAdmin  bool     `json:"isAdmin"`
		Limited  bool     `json:"limited"`
		Folders  []string `json:"folders"`
		again
	}
	if !decodeBody(w, r, &in, true) {
		return
	}
	l, msg := s.limitsOf(in.Limited, in.Folders, nil)
	if msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	if in.IsAdmin && !s.reauth(w, r, in.again) {
		return
	}
	u, err := s.Auth.CreateLimited(in.Username, in.Password, in.IsAdmin, l)
	if err != nil {
		s.userFail(w, err)
		return
	}
	a, err := s.asAccount(u, 0)
	if err != nil {
		s.userFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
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
		again
	}
	if !ok || !decodeBody(w, r, &in, true) {
		return
	}
	// Your own goes through PUT /api/me/password, which asks the current one.
	if me, _ := auth.UserFrom(r.Context()); me.ID == id {
		s.userFail(w, auth.ErrSelf)
		return
	}
	them, err := s.Auth.User(id)
	if err != nil {
		s.userFail(w, err)
		return
	}
	if them.IsAdmin && !s.reauth(w, r, in.again) {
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
	if me.ID == id {
		s.userFail(w, auth.ErrSelf)
		return
	}
	them, err := s.Auth.User(id)
	if err != nil {
		s.userFail(w, err)
		return
	}
	if them.IsAdmin {
		var in again
		if r.ContentLength != 0 && !decodeBody(w, r, &in, true) {
			return
		}
		if !s.reauth(w, r, in) {
			return
		}
	}
	if err := s.Auth.DeleteUser(id, me.ID); err != nil {
		s.userFail(w, err)
		return
	}
	s.signedOut(id)
	s.forgetScope(id)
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
	s.sessionsEnded()
	w.WriteHeader(http.StatusNoContent)
}

// Two-step login (internal/auth/otp.go). The secret and the spare codes are
// sent once and never logged.

type otpRequest struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

func otpBody(w http.ResponseWriter, r *http.Request) (otpRequest, auth.User, bool) {
	var in otpRequest
	me, _ := auth.UserFrom(r.Context())
	w.Header().Set("Cache-Control", "no-store")
	return in, me, decodeBody(w, r, &in, true)
}

func (s *server) startOTP(w http.ResponseWriter, r *http.Request) {
	in, me, ok := otpBody(w, r)
	if !ok {
		return
	}
	secret, uri, err := s.Auth.StartOTP(me, in.Password, clientIP(r))
	if err != nil {
		s.userFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"secret": secret, "uri": uri})
}

func (s *server) confirmOTP(w http.ResponseWriter, r *http.Request) {
	in, me, ok := otpBody(w, r)
	if !ok {
		return
	}
	var codes []string
	c, err := r.Cookie(auth.CookieName)
	if err == nil {
		codes, err = s.Auth.ConfirmOTP(me, in.Code, c.Value, clientIP(r))
	}
	if err != nil {
		s.userFail(w, err)
		return
	}
	s.links.drop(me.ID)
	s.zips.drop(me.ID)
	s.sessionsEnded()
	writeJSON(w, http.StatusOK, map[string][]string{"codes": codes})
}

func (s *server) offOTP(w http.ResponseWriter, r *http.Request) {
	in, me, ok := otpBody(w, r)
	if !ok {
		return
	}
	if err := s.Auth.TurnOffOTP(me, in.Password, in.Code, clientIP(r)); err != nil {
		s.userFail(w, err)
		return
	}
	s.sessionsEnded()
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) spareCodes(w http.ResponseWriter, r *http.Request) {
	in, me, ok := otpBody(w, r)
	if !ok {
		return
	}
	codes, err := s.Auth.NewSpareCodes(me, in.Password, in.Code, clientIP(r))
	if err != nil {
		s.userFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]string{"codes": codes})
}

// removeOTP is for an account that lost its phone; it is signed out too.
func (s *server) removeOTP(w http.ResponseWriter, r *http.Request) {
	id, ok := accountID(w, r)
	if !ok {
		return
	}
	me, _ := auth.UserFrom(r.Context())
	if me.ID == id {
		s.userFail(w, auth.ErrSelf)
		return
	}
	var in again
	if r.ContentLength != 0 && !decodeBody(w, r, &in, true) {
		return
	}
	if !s.reauth(w, r, in) {
		return
	}
	if err := s.Auth.RemoveOTP(id, me.ID); err != nil {
		s.userFail(w, err)
		return
	}
	s.signedOut(id)
	w.WriteHeader(http.StatusNoContent)
}
