package api

import (
	"net/http/httptest"
	"testing"

	"github.com/davidho/media-explorer/internal/auth"
)

func TestTicketsDropByUser(t *testing.T) {
	var ts tickets
	mine, _ := ts.issue(1, 1)
	theirs, _ := ts.issue(2, 2)
	ts.drop(2)
	if _, _, ok := ts.file(mine); !ok {
		t.Fatal("another user's link went too")
	}
	if _, _, ok := ts.file(theirs); ok {
		t.Fatal("the link of a dropped user still opens")
	}
}

func TestUserFailDoesNotSignOut(t *testing.T) {
	w := httptest.NewRecorder()
	(&server{}).userFail(w, auth.ErrOldPassword)
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
}
