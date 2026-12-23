package httpapi

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/devsnurul/simple_panel/internal/identity"
)

func TestTwoFactorAndSessionsOverHTTP(t *testing.T) {
	s, owner := setup(t)
	user := addUser(t, owner, "dev", "developer")
	const password = `"password":"a long test password"`
	if v := parse[identity.TwoFactorSetup](t, user.expect(200, "POST", "/api/v1/auth/two-factor", `{`+password+`}`)); !strings.HasPrefix(v.URI, "otpauth://totp/Simple%20Panel:dev@example.com?") {
		t.Errorf("setup: %+v", v)
	}
	if body := user.expect(422, "POST", "/api/v1/auth/two-factor/confirm", `{"code":"x"}`); !strings.Contains(body, `"code":`) {
		t.Errorf("wrong code: %s", body)
	}
	if _, err := s.Pool.Exec(context.Background(), `UPDATE users SET totp_enabled = true WHERE email = 'dev@example.com';
		INSERT INTO recovery_codes SELECT id, sha256('RECOVERY') FROM users WHERE email = 'dev@example.com'`); err != nil {
		t.Fatal(err)
	}
	fresh := &client{t: t, h: owner.h}
	if body := fresh.expect(401, "POST", "/api/v1/auth/login", `{"email":"dev@example.com",`+password+`}`); !strings.Contains(body, "two_factor_required") {
		t.Errorf("missing code: %s", body)
	}
	fresh.expect(422, "POST", "/api/v1/auth/login", `{"email":"dev@example.com",`+password+`,"code":"wrong"}`)
	w := fresh.do("POST", "/api/v1/auth/login", `{"email":"dev@example.com",`+password+`,"code":"reco-very"}`)
	if w.Code != 200 {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	fresh.cookie = w.Result().Cookies()[0]

	list := parse[[]identity.Session](t, fresh.expect(200, "GET", "/api/v1/auth/sessions", ""))
	if len(list) != 2 || !list[0].Current {
		t.Fatalf("sessions: %+v", list)
	}
	owner.expect(404, "DELETE", fmt.Sprintf("/api/v1/auth/sessions/%d", list[1].ID), "")
	fresh.expect(204, "DELETE", fmt.Sprintf("/api/v1/auth/sessions/%d", list[1].ID), "")
	user.expect(401, "GET", "/api/v1/auth/me", "")

	me := parse[identity.User](t, fresh.expect(200, "GET", "/api/v1/auth/me", ""))
	if !me.TwoFactor {
		t.Error("the account does not show two-factor sign-in")
	}
	owner.expect(204, "DELETE", fmt.Sprintf("/api/v1/users/%d/two-factor", me.ID), "")
	user.login("dev@example.com", "a long test password")
}
