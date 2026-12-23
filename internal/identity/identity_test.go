package identity

import (
	"context"
	"errors"
	"math"
	"net/netip"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devsnurul/simple_panel/internal/audit"
	"github.com/devsnurul/simple_panel/internal/database/dbtest"
	"github.com/devsnurul/simple_panel/internal/secret"
)

const testPassword = "correct horse battery"

var ctx = context.Background()

func setup(t *testing.T) (*Service, *pgxpool.Pool) {
	t.Parallel()
	pool := dbtest.New(t)
	secrets, err := secret.NewBox(make([]byte, secret.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	return NewService(pool, secrets), pool
}

func addUser(t *testing.T, s *Service, name string, role Role) Actor {
	t.Helper()
	u, err := s.create(ctx, nil, netip.Addr{}, NewUser{Email: name + "@example.com", Name: name, Password: testPassword, Role: role})
	if err != nil {
		t.Fatal(err)
	}
	return Actor{User: u}
}

func login(t *testing.T, s *Service, a Actor) string {
	t.Helper()
	token, _, err := s.Login(ctx, Credentials{Email: a.Email, Password: testPassword}, netip.Addr{}, "")
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func expect(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("got error %v, want %v", got, want)
	}
}

func TestPasswordHash(t *testing.T) {
	h := hashPassword("secret")
	if h == hashPassword("secret") {
		t.Error("hashes must be salted")
	}
	if ok, err := verifyPassword(h, "secret"); !ok || err != nil {
		t.Errorf("correct password rejected: %v", err)
	}
	if ok, _ := verifyPassword(h, "Secret"); ok {
		t.Error("wrong password accepted")
	}
	for _, bad := range []string{"", "secret", "$argon2id$v=19$m=1,t=0,p=0$AA$AA", strings.TrimSuffix(h, h[len(h)-4:])} {
		if ok, err := verifyPassword(bad, "secret"); ok || err == nil {
			t.Errorf("malformed hash %q accepted", bad)
		}
	}
}

func TestLoginAndSessionLifecycle(t *testing.T) {
	s, pool := setup(t)
	a := addUser(t, s, "ann", Viewer)

	for _, c := range [][2]string{{a.Email, "wrong password!"}, {"nobody@example.com", testPassword}, {"\x00", testPassword}} {
		_, _, err := s.Login(ctx, Credentials{Email: c[0], Password: c[1]}, netip.Addr{}, "")
		expect(t, err, ErrInvalidCredentials)
	}
	token, _, err := s.Login(ctx, Credentials{Email: "ANN@example.com", Password: testPassword}, netip.Addr{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if u, err := s.Authenticate(ctx, token); err != nil || u.ID != a.ID {
		t.Fatalf("got %v, %v", u, err)
	}
	_, err = s.Authenticate(ctx, "forged")
	expect(t, err, ErrUnauthenticated)

	var raw int
	pool.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE token_hash = $1`, []byte(token)).Scan(&raw)
	if raw != 0 {
		t.Error("token stored unhashed")
	}
	if err := s.Logout(ctx, token); err != nil {
		t.Fatal(err)
	}
	_, err = s.Authenticate(ctx, token)
	expect(t, err, ErrUnauthenticated)
}

func TestSessionsExpire(t *testing.T) {
	for _, change := range []string{"expires_at = now()", "last_seen_at = now() - interval '25 hours'"} {
		t.Run(change, func(t *testing.T) {
			s, pool := setup(t)
			token := login(t, s, addUser(t, s, "ann", Viewer))
			if _, err := pool.Exec(ctx, "UPDATE sessions SET "+change); err != nil {
				t.Fatal(err)
			}
			_, err := s.Authenticate(ctx, token)
			expect(t, err, ErrUnauthenticated)
			if n, err := s.DeleteExpiredSessions(ctx); n != 1 || err != nil {
				t.Errorf("deleted %d, %v", n, err)
			}
		})
	}
}

func TestCreateValidatesAndEnforcesRank(t *testing.T) {
	s, _ := setup(t)
	owner, admin := addUser(t, s, "owner", Owner), addUser(t, s, "admin", Admin)
	valid := NewUser{Email: "new@example.com", Name: "New", Password: testPassword, Role: Viewer}

	_, err := s.Create(ctx, owner, NewUser{Email: "Bob <b@example.com>", Password: "short", Role: "root"})
	var invalid ValidationError
	if !errors.As(err, &invalid) || len(invalid) != 4 {
		t.Errorf("got %v, want four invalid fields", err)
	}
	for _, role := range []Role{Owner, Admin} {
		n := valid
		n.Role = role
		_, err := s.Create(ctx, admin, n)
		expect(t, err, ErrForbidden)
	}
	_, err = s.Create(ctx, Actor{User: User{ID: admin.ID, Role: Developer}}, valid)
	expect(t, err, ErrForbidden)
	if _, err := s.Create(ctx, admin, valid); err != nil {
		t.Fatal(err)
	}
	valid.Email = "NEW@example.com"
	_, err = s.Create(ctx, admin, valid)
	expect(t, err, ErrEmailTaken)
}

func TestUpdateEnforcesRank(t *testing.T) {
	s, _ := setup(t)
	owner, admin, viewer := addUser(t, s, "owner", Owner), addUser(t, s, "admin", Admin), addUser(t, s, "viewer", Viewer)
	peer := addUser(t, s, "peer", Admin)
	no, toAdmin, toDev := false, Admin, Developer

	for name, c := range map[string]struct {
		actor Actor
		id    int64
		ch    Changes
		want  error
	}{
		"admin deactivates owner": {admin, owner.ID, Changes{Active: &no}, ErrForbidden},
		"admin deactivates peer":  {admin, peer.ID, Changes{Active: &no}, ErrForbidden},
		"admin promotes to admin": {admin, viewer.ID, Changes{Role: &toAdmin}, ErrForbidden},
		"viewer promotes":         {viewer, peer.ID, Changes{Role: &toDev}, ErrForbidden},
		"own account":             {owner, owner.ID, Changes{Active: &no}, ErrOwnAccount},
		"missing user":            {owner, 9999, Changes{Active: &no}, ErrNotFound},
		"admin changes viewer":    {admin, viewer.ID, Changes{Role: &toDev}, nil},
	} {
		if _, err := s.Update(ctx, c.actor, c.id, c.ch); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
}

func TestDeactivationEndsSessionsAndIsAudited(t *testing.T) {
	s, pool := setup(t)
	owner, dev := addUser(t, s, "owner", Owner), addUser(t, s, "dev", Developer)
	token, no := login(t, s, dev), false
	if _, err := s.Update(ctx, owner, dev.ID, Changes{Active: &no}); err != nil {
		t.Fatal(err)
	}
	_, err := s.Authenticate(ctx, token)
	expect(t, err, ErrUnauthenticated)
	_, _, err = s.Login(ctx, Credentials{Email: dev.Email, Password: testPassword}, netip.Addr{}, "")
	expect(t, err, ErrInvalidCredentials)

	records, err := audit.List(ctx, pool, math.MaxInt64, 2)
	if err != nil || len(records) != 2 || records[1].Action != "user.update" || *records[1].ActorEmail != owner.Email {
		t.Errorf("got %+v, %v", records, err)
	}
}

func TestOwnersCannotRemoveEachOtherAtOnce(t *testing.T) {
	s, pool := setup(t)
	a, b := addUser(t, s, "a", Owner), addUser(t, s, "b", Owner)
	no := false
	errs := make(chan error, 2)
	go func() { _, err := s.Update(ctx, a, b.ID, Changes{Active: &no}); errs <- err }()
	go func() { _, err := s.Update(ctx, b, a.ID, Changes{Active: &no}); errs <- err }()
	first, second := <-errs, <-errs
	if (first == nil) == (second == nil) || !errors.Is(errors.Join(first, second), ErrLastOwner) {
		t.Errorf("got %v and %v, want exactly one ErrLastOwner", first, second)
	}
	var owners int
	pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE role = 'owner' AND active`).Scan(&owners)
	if owners != 1 {
		t.Errorf("%d active owners left", owners)
	}
}

func TestPasswordChangeAndReset(t *testing.T) {
	s, _ := setup(t)
	a := addUser(t, s, "ann", Viewer)
	current, other := login(t, s, a), login(t, s, a)
	const next = "another long password"

	expectInvalid(t, s.ChangePassword(ctx, a, current, "wrong password!", next), "password")
	if err := s.ChangePassword(ctx, a, current, testPassword, next); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, current); err != nil {
		t.Errorf("current session ended: %v", err)
	}
	_, err := s.Authenticate(ctx, other)
	expect(t, err, ErrUnauthenticated)
	_, _, err = s.Login(ctx, Credentials{Email: a.Email, Password: testPassword}, netip.Addr{}, "")
	expect(t, err, ErrInvalidCredentials)

	generated, err := s.ResetPassword(ctx, a.Email)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Authenticate(ctx, current)
	expect(t, err, ErrUnauthenticated)
	if _, _, err := s.Login(ctx, Credentials{Email: a.Email, Password: generated}, netip.Addr{}, ""); err != nil {
		t.Error(err)
	}
	_, err = s.ResetPassword(ctx, "nobody@example.com")
	expect(t, err, ErrNotFound)
}
