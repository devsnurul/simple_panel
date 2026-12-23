package identity

import (
	"encoding/base32"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devsnurul/simple_panel/internal/secret"
)

func TestTOTPMatchesRFC6238(t *testing.T) {
	key := []byte("12345678901234567890")
	for unix, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 20000000000: "353130"} {
		if got := totp(key, unix/totpPeriod); got != want {
			t.Errorf("at %d: got %s, want %s", unix, got, want)
		}
		for offset, ok := range map[int64]bool{-60: false, -30: true, 0: true, 30: true, 60: false} {
			if _, got := matchTOTP(key, want, time.Unix(unix/totpPeriod*totpPeriod+offset, 0)); got != ok {
				t.Errorf("%s used %ds away: got %v", want, offset, got)
			}
		}
	}
}

func expectInvalid(t *testing.T, err error, field string) {
	t.Helper()
	var invalid ValidationError
	if !errors.As(err, &invalid) || invalid[field] == "" {
		t.Errorf("got error %v, want an invalid %s", err, field)
	}
}

// enable turns two-factor sign-in on and returns the key and recovery codes.
func enable(t *testing.T, s *Service, a Actor, token string) (key []byte, codes []string) {
	t.Helper()
	setup, err := s.StartTwoFactor(ctx, a, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if key, err = base32.StdEncoding.DecodeString(setup.Secret); err != nil || !strings.Contains(setup.URI, "secret="+setup.Secret) {
		t.Fatalf("%+v, %v", setup, err)
	}
	if codes, err = s.ConfirmTwoFactor(ctx, a, token, totp(key, time.Now().Unix()/totpPeriod)); err != nil {
		t.Fatal(err)
	}
	return key, codes
}

func TestTwoFactorSignIn(t *testing.T) {
	s, pool := setup(t)
	a := addUser(t, s, "ann", Viewer)
	here, elsewhere := login(t, s, a), login(t, s, a)
	try := func(code string) error {
		_, _, err := s.Login(ctx, Credentials{a.Email, testPassword, code}, netip.Addr{}, "")
		return err
	}

	_, err := s.StartTwoFactor(ctx, a, "wrong password!")
	expectInvalid(t, err, "password")
	_, err = s.ConfirmTwoFactor(ctx, a, here, "123456")
	expect(t, err, ErrTwoFactorOff)
	if _, err := s.StartTwoFactor(ctx, a, testPassword); err != nil {
		t.Fatal(err)
	}
	_, err = s.ConfirmTwoFactor(ctx, a, here, "")
	expectInvalid(t, err, "code")
	expect(t, try(""), nil) // an unfinished setup must not lock anyone out

	key, codes := enable(t, s, a, here)
	if u, err := s.Authenticate(ctx, here); err != nil || !u.TwoFactor {
		t.Errorf("this session: %+v, %v", u, err)
	}
	_, err = s.Authenticate(ctx, elsewhere)
	expect(t, err, ErrUnauthenticated)
	_, err = s.StartTwoFactor(ctx, a, testPassword)
	expect(t, err, ErrTwoFactorOn)

	expect(t, try(""), ErrTwoFactorRequired)
	_, _, err = s.Login(ctx, Credentials{a.Email, "wrong password!", codes[0]}, netip.Addr{}, "")
	expect(t, err, ErrInvalidCredentials)
	now := time.Now().Unix() / totpPeriod
	expectInvalid(t, try(totp(key, now)), "code") // used to confirm
	next := totp(key, now+1)
	expect(t, try(next[:3]+" "+next[3:]), nil)
	expectInvalid(t, try(next), "code")
	expect(t, try(strings.ToLower(codes[0])), nil)
	expectInvalid(t, try(codes[0]), "code")

	var plain int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE position($1::bytea IN totp_secret) > 0`, key).Scan(&plain); err != nil || plain != 0 {
		t.Errorf("secret stored readably: %d, %v", plain, err)
	}

	expectInvalid(t, s.DisableTwoFactor(ctx, a, "wrong password!", codes[1]), "password")
	expectInvalid(t, s.DisableTwoFactor(ctx, a, testPassword, "AAAA-BBBB"), "code")
	expect(t, s.DisableTwoFactor(ctx, a, testPassword, codes[1]), nil)
	expect(t, try(""), nil)
	expect(t, s.DisableTwoFactor(ctx, a, testPassword, codes[2]), ErrTwoFactorOff)
}

func TestTwoFactorGuessesAreLimitedPerAccount(t *testing.T) {
	s, pool := setup(t)
	a := addUser(t, s, "ann", Viewer)
	key, codes := enable(t, s, a, login(t, s, a))
	next := func() string { return totp(key, time.Now().Unix()/totpPeriod+1) }
	wrong := "000000"
	for step := time.Now().Unix()/totpPeriod - 2; step < time.Now().Unix()/totpPeriod+4; step++ {
		if totp(key, step) == wrong {
			t.Skip("the made-up code happens to be right")
		}
	}
	// Concurrent guesses must be counted too.
	var guesses sync.WaitGroup
	for range maxCodeGuesses {
		guesses.Go(func() {
			_, _, err := s.Login(ctx, Credentials{a.Email, testPassword, wrong}, netip.Addr{}, "")
			expectInvalid(t, err, "code")
		})
	}
	guesses.Wait()
	_, _, err := s.Login(ctx, Credentials{a.Email, testPassword, next()}, netip.Addr{}, "")
	expect(t, err, ErrTooManyCodes)
	expect(t, s.DisableTwoFactor(ctx, a, testPassword, next()), ErrTooManyCodes)
	if _, _, err := s.Login(ctx, Credentials{a.Email, testPassword, codes[0]}, netip.Addr{}, ""); err != nil {
		t.Errorf("recovery code while locked out: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET totp_failed_at = now() - interval '1 hour'`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Login(ctx, Credentials{a.Email, testPassword, next()}, netip.Addr{}, ""); err != nil {
		t.Errorf("after waiting: %v", err)
	}
}

func TestTwoFactorReset(t *testing.T) {
	s, pool := setup(t)
	owner, admin, peer, viewer := addUser(t, s, "owner", Owner), addUser(t, s, "admin", Admin), addUser(t, s, "peer", Admin), addUser(t, s, "viewer", Viewer)
	for _, a := range []Actor{owner, peer, viewer} {
		enable(t, s, a, login(t, s, a))
	}
	expect(t, s.ResetTwoFactor(ctx, admin, owner.ID), ErrForbidden)
	expect(t, s.ResetTwoFactor(ctx, admin, peer.ID), ErrForbidden)
	expect(t, s.ResetTwoFactor(ctx, viewer, peer.ID), ErrForbidden)
	expect(t, s.ResetTwoFactor(ctx, owner, owner.ID), ErrOwnAccount)
	expect(t, s.ResetTwoFactor(ctx, owner, 999999), ErrNotFound)
	expect(t, s.ResetTwoFactor(ctx, admin, viewer.ID), nil)
	expect(t, s.ResetTwoFactor(ctx, admin, viewer.ID), ErrTwoFactorOff)
	login(t, s, viewer)
	expect(t, s.ResetTwoFactorByEmail(ctx, "OWNER@example.com"), nil)
	login(t, s, owner)

	var left int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM recovery_codes WHERE user_id <> $1`, peer.ID).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d recovery codes left, %v", left, err)
	}
}

func TestTwoFactorNeedsAKey(t *testing.T) {
	s, _ := setup(t)
	a := addUser(t, s, "ann", Viewer)
	s.secrets = secret.Box{}
	_, err := s.StartTwoFactor(ctx, a, testPassword)
	expect(t, err, secret.ErrNoKey)
}

func TestSessions(t *testing.T) {
	s, pool := setup(t)
	a, b := addUser(t, s, "ann", Viewer), addUser(t, s, "bob", Viewer)
	ip := netip.MustParseAddr("192.0.2.7")
	here, _, err := s.Login(ctx, Credentials{Email: a.Email, Password: testPassword}, ip, strings.Repeat("ü", 400))
	if err != nil {
		t.Fatal(err)
	}
	other, third, bobs := login(t, s, a), login(t, s, a), login(t, s, b)
	list := func() []Session {
		t.Helper()
		v, err := s.Sessions(ctx, a, here, 1<<62, 50)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := list()
	if len(v) != 3 || !v[2].Current || v[0].Current || v[2].IP == nil || *v[2].IP != ip || len([]rune(v[2].UserAgent)) != 300 || v[0].IP != nil {
		t.Fatalf("sessions: %+v", v)
	}
	theirs, err := s.Sessions(ctx, b, bobs, 1<<62, 50)
	if err != nil || len(theirs) != 1 {
		t.Fatalf("%+v, %v", theirs, err)
	}
	expect(t, s.EndSession(ctx, a, theirs[0].ID), ErrSessionNotFound)
	expect(t, s.EndSession(ctx, a, v[0].ID), nil)
	_, err = s.Authenticate(ctx, third)
	expect(t, err, ErrUnauthenticated)
	_, err = s.Authenticate(ctx, other)
	expect(t, err, nil)
	expect(t, s.EndOtherSessions(ctx, a, here), nil)
	if v := list(); len(v) != 1 || !v[0].Current {
		t.Errorf("after ending the others: %+v", v)
	}
	_, err = s.Authenticate(ctx, bobs)
	expect(t, err, nil)
	if _, err := pool.Exec(ctx, `UPDATE sessions SET last_seen_at = now() - interval '25 hours'`); err != nil {
		t.Fatal(err)
	}
	if v := list(); len(v) != 0 {
		t.Errorf("expired sessions listed: %+v", v)
	}
}
