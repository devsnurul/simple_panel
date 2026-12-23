// Package identity manages accounts, passwords, sessions and permissions.
package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"net/mail"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devsnurul/simple_panel/internal/audit"
)

const (
	SessionLifetime = 7 * 24 * time.Hour
	sessionIdle     = 24 * time.Hour

	minPasswordLength = 12
	maxPasswordLength = 256
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrUnauthenticated    = errors.New("not signed in")
	ErrForbidden          = errors.New("not allowed for this role")
	ErrNotFound           = errors.New("user not found")
	ErrEmailTaken         = errors.New("email already in use")
	ErrOwnAccount         = errors.New("cannot change your own role or status")
	ErrLastOwner          = errors.New("at least one active owner is required")
)

// ValidationError maps a field name to what is wrong with it.
type ValidationError map[string]string

func (ValidationError) Error() string { return "invalid input" }

type User struct {
	ID        int64     `json:"id"`
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	Role      Role      `json:"role"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"created_at"`
}

const userColumns = `id, email, name, role, active, created_at`

// Actor is the signed-in user making a change, and where from.
type Actor struct {
	User
	IP netip.Addr
}

type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool} }

type NewUser struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Password string `json:"password"`
	Role     Role   `json:"role"`
}

func (n *NewUser) normalize() error {
	n.Email = strings.ToLower(strings.TrimSpace(n.Email))
	n.Name = strings.TrimSpace(n.Name)
	invalid := ValidationError{}
	if addr, err := mail.ParseAddress(n.Email); err != nil || addr.Address != n.Email || len(n.Email) > 254 {
		invalid["email"] = "Enter a valid email address."
	}
	if n.Name == "" || utf8.RuneCountInString(n.Name) > 100 || !storable(n.Name) {
		invalid["name"] = "Enter a name of up to 100 characters."
	}
	if !n.Role.Valid() {
		invalid["role"] = "Choose a valid role."
	}
	if msg := checkPassword(n.Password); msg != "" {
		invalid["password"] = msg
	}
	if len(invalid) > 0 {
		return invalid
	}
	return nil
}

// storable rejects text PostgreSQL refuses to store.
func storable(s string) bool { return utf8.ValidString(s) && !strings.ContainsRune(s, 0) }

func checkPassword(p string) string {
	if utf8.RuneCountInString(p) < minPasswordLength {
		return "Use at least 12 characters."
	}
	if len(p) > maxPasswordLength {
		return "Use at most 256 bytes."
	}
	return ""
}

// Create adds an account on behalf of actor.
func (s *Service) Create(ctx context.Context, actor Actor, n NewUser) (User, error) {
	if err := n.normalize(); err != nil {
		return User{}, err
	}
	if !actor.Role.Can(ManageUsers) || !actor.Role.canAssign(n.Role) {
		return User{}, ErrForbidden
	}
	return s.create(ctx, &actor.ID, actor.IP, n)
}

// CreateOwner adds an owner with a generated password. It is only for the
// command line, where access to the machine is the authorization.
func (s *Service) CreateOwner(ctx context.Context, email, name string) (password string, err error) {
	n := NewUser{Email: email, Name: name, Role: Owner, Password: rand.Text()}
	if err := n.normalize(); err != nil {
		return "", err
	}
	_, err = s.create(ctx, nil, netip.Addr{}, n)
	return n.Password, err
}

func (s *Service) create(ctx context.Context, actorID *int64, ip netip.Addr, n NewUser) (u User, err error) {
	hash := hashPassword(n.Password)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, `INSERT INTO users (email, name, password_hash, role)
			VALUES ($1, $2, $3, $4) RETURNING `+userColumns, n.Email, n.Name, hash, n.Role)
		u, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[User])
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23505" {
			return ErrEmailTaken
		}
		if err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{ActorID: actorID, Action: "user.create", TargetType: "user",
			TargetID: &u.ID, IP: ip, Details: map[string]any{"email": u.Email, "role": u.Role}})
	})
	return u, err
}

// List returns users with an ID below before, newest first.
func (s *Service) List(ctx context.Context, before int64, limit int) ([]User, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+userColumns+` FROM users WHERE id < $1 ORDER BY id DESC LIMIT $2`, before, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[User])
}

type Changes struct {
	Role   *Role `json:"role"`
	Active *bool `json:"active"`
}

// Update changes another account's role or status. Deactivation ends its sessions.
func (s *Service) Update(ctx context.Context, actor Actor, id int64, c Changes) (u User, err error) {
	if c.Role != nil && !c.Role.Valid() {
		return User{}, ValidationError{"role": "Choose a valid role."}
	}
	if actor.ID == id {
		return User{}, ErrOwnAccount
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Locking every active owner first makes concurrent changes to owners
		// take turns, so two owners cannot demote each other.
		rows, _ := tx.Query(ctx, `SELECT id FROM users WHERE role = 'owner' AND active ORDER BY id FOR UPDATE`)
		owners, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		rows, _ = tx.Query(ctx, `SELECT `+userColumns+` FROM users WHERE id = $1 FOR UPDATE`, id)
		before, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[User])
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		u = before
		if c.Role != nil {
			u.Role = *c.Role
		}
		if c.Active != nil {
			u.Active = *c.Active
		}
		if !actor.Role.Can(ManageUsers) || !actor.Role.canAssign(before.Role) || !actor.Role.canAssign(u.Role) {
			return ErrForbidden
		}
		if len(owners) == 1 && owners[0] == id && (u.Role != Owner || !u.Active) {
			return ErrLastOwner
		}
		if u == before {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET role = $2, active = $3, updated_at = now() WHERE id = $1`,
			id, u.Role, u.Active); err != nil {
			return err
		}
		if !u.Active {
			if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, id); err != nil {
				return err
			}
			if err := disconnectAI(ctx, tx, id); err != nil {
				return err
			}
		}
		return audit.Write(ctx, tx, audit.Entry{ActorID: &actor.ID, Action: "user.update", TargetType: "user",
			TargetID: &id, IP: actor.IP, Details: map[string]any{
				"role":   map[string]any{"from": before.Role, "to": u.Role},
				"active": map[string]any{"from": before.Active, "to": u.Active},
			}})
	})
	return u, err
}

// ChangePassword replaces the actor's password and ends their other sessions.
func (s *Service) ChangePassword(ctx context.Context, actor Actor, token, current, next string) error {
	if msg := checkPassword(next); msg != "" {
		return ValidationError{"new_password": msg}
	}
	var hash string
	if err := s.pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE id = $1`, actor.ID).Scan(&hash); err != nil {
		return err
	}
	if len(current) > maxPasswordLength {
		return ErrInvalidCredentials
	}
	if ok, err := verifyPassword(hash, current); err != nil {
		return err
	} else if !ok {
		return ErrInvalidCredentials
	}
	return s.setPassword(ctx, &actor.ID, actor.IP, actor.ID, next, hashToken(token))
}

// ResetPassword sets a generated password. Like CreateOwner, it is only for the
// command line.
func (s *Service) ResetPassword(ctx context.Context, email string) (password string, err error) {
	var id int64
	err = s.pool.QueryRow(ctx, `SELECT id FROM users WHERE lower(email) = lower($1)`, strings.TrimSpace(email)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	} else if err != nil {
		return "", err
	}
	password = rand.Text()
	return password, s.setPassword(ctx, nil, netip.Addr{}, id, password, []byte{})
}

func (s *Service) setPassword(ctx context.Context, actorID *int64, ip netip.Addr, id int64, password string, keepSession []byte) error {
	hash := hashPassword(password)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE users SET password_hash = $2, updated_at = now() WHERE id = $1`, id, hash); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1 AND token_hash <> $2`, id, keepSession); err != nil {
			return err
		}
		if err := disconnectAI(ctx, tx, id); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{ActorID: actorID, Action: "user.password_change",
			TargetType: "user", TargetID: &id, IP: ip})
	})
}

// Login checks credentials and starts a session, returning its token.
func (s *Service) Login(ctx context.Context, email, password string, ip netip.Addr) (string, User, error) {
	email = strings.TrimSpace(email)
	if !storable(email) || len(password) > maxPasswordLength {
		return "", User{}, ErrInvalidCredentials
	}
	var u User
	var hash string
	err := s.pool.QueryRow(ctx, `SELECT `+userColumns+`, password_hash FROM users WHERE lower(email) = lower($1)`, email).
		Scan(&u.ID, &u.Email, &u.Name, &u.Role, &u.Active, &u.CreatedAt, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		verifyPassword(dummyHash, password)
		return "", User{}, ErrInvalidCredentials
	} else if err != nil {
		return "", User{}, err
	}
	ok, err := verifyPassword(hash, password)
	if err != nil {
		return "", User{}, err
	}
	if !ok || !u.Active {
		err := audit.Write(ctx, s.pool, audit.Entry{Action: "session.login_failed", TargetType: "user", TargetID: &u.ID, IP: ip})
		return "", User{}, errors.Join(ErrInvalidCredentials, err)
	}

	token := rand.Text() + rand.Text()
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Re-checking the hash under a row lock stops a login with the old
		// password from outliving a simultaneous password change.
		tag, err := tx.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at)
			SELECT $1, id, $4 FROM users WHERE id = $2 AND password_hash = $3 AND active FOR SHARE`,
			hashToken(token), u.ID, hash, time.Now().Add(SessionLifetime))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrInvalidCredentials
		}
		return audit.Write(ctx, tx, audit.Entry{ActorID: &u.ID, Action: "session.login", TargetType: "user", TargetID: &u.ID, IP: ip})
	})
	return token, u, err
}

// Authenticate returns the active user who owns a valid session token.
func (s *Service) Authenticate(ctx context.Context, token string) (User, error) {
	var u User
	var stale bool
	hash := hashToken(token)
	err := s.pool.QueryRow(ctx, `SELECT u.id, u.email, u.name, u.role, u.active, u.created_at,
			s.last_seen_at < now() - interval '1 minute'
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND u.active AND s.expires_at > now()
			AND s.last_seen_at > now() - make_interval(secs => $2)`, hash, sessionIdle.Seconds()).
		Scan(&u.ID, &u.Email, &u.Name, &u.Role, &u.Active, &u.CreatedAt, &stale)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrUnauthenticated
	} else if err != nil {
		return User{}, err
	}
	if stale {
		_, err = s.pool.Exec(ctx, `UPDATE sessions SET last_seen_at = now() WHERE token_hash = $1`, hash)
	}
	return u, err
}

func (s *Service) Logout(ctx context.Context, token string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, hashToken(token))
	return err
}

// DeleteExpiredSessions removes sessions that can no longer be used.
func (s *Service) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM sessions
		WHERE expires_at <= now() OR last_seen_at <= now() - make_interval(secs => $1)`, sessionIdle.Seconds())
	return tag.RowsAffected(), err
}

// disconnectAI ends access given to AI applications. Like sessions, it must not
// outlive a password that may have been stolen.
func disconnectAI(ctx context.Context, tx pgx.Tx, userID int64) error {
	_, err := tx.Exec(ctx, `UPDATE mcp_grants SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, userID)
	return err
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
