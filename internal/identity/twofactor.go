package identity

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/devsnurul/simple_panel/internal/audit"
)

// Two-factor sign-in uses time-based codes (RFC 6238) with the settings every
// authenticator app supports: SHA-1, six digits, 30 seconds.

const (
	totpPeriod     = 30
	recoveryCount  = 10
	maxCodeGuesses = 10
	guessWindow    = 15 * time.Minute
)

var (
	ErrTwoFactorRequired = errors.New("a two-factor code is required")
	ErrTooManyCodes      = errors.New("too many wrong two-factor codes")
	ErrTwoFactorOn       = errors.New("two-factor sign-in is already on")
	ErrTwoFactorOff      = errors.New("two-factor sign-in is not set up")

	errWrongCode     = ValidationError{"code": "This code is not valid. Wait for a new one and try again."}
	errWrongPassword = ValidationError{"password": "This is not your current password."}
)

func totp(secret []byte, step int64) string {
	mac := hmac.New(sha1.New, secret)
	binary.Write(mac, binary.BigEndian, step)
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 15
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(sum[offset:])&0x7fffffff%1_000_000)
}

// matchTOTP returns the time step a code belongs to. One step either way
// allows for clocks that differ and slow typing.
func matchTOTP(secret []byte, code string, now time.Time) (step int64, ok bool) {
	current := now.Unix() / totpPeriod
	for s := current - 1; s <= current+1; s++ {
		if subtle.ConstantTimeCompare([]byte(totp(secret, s)), []byte(code)) == 1 {
			step, ok = s, true
		}
	}
	return step, ok
}

// cleanCode removes the separators people type or copy.
func cleanCode(code string) string {
	return strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(code))
}

func secretContext(userID int64) string { return fmt.Sprintf("totp:%d", userID) }

// TwoFactorSetup is what an authenticator app needs. It is shown once.
type TwoFactorSetup struct {
	Secret string `json:"secret"`
	URI    string `json:"uri"`
}

// StartTwoFactor creates a secret. Nothing changes until a code confirms it.
func (s *Service) StartTwoFactor(ctx context.Context, actor Actor, password string) (TwoFactorSetup, error) {
	if err := s.checkOwnPassword(ctx, actor.ID, password); err != nil {
		return TwoFactorSetup{}, err
	}
	key := make([]byte, 20)
	rand.Read(key)
	sealed, err := s.secrets.Seal(key, secretContext(actor.ID))
	if err != nil {
		return TwoFactorSetup{}, err
	}
	tag, err := s.pool.Exec(ctx, `UPDATE users SET totp_secret = $2 WHERE id = $1 AND NOT totp_enabled`, actor.ID, sealed)
	if err != nil {
		return TwoFactorSetup{}, err
	}
	if tag.RowsAffected() == 0 {
		return TwoFactorSetup{}, ErrTwoFactorOn
	}
	text := base32.StdEncoding.EncodeToString(key)
	return TwoFactorSetup{text, "otpauth://totp/" + url.PathEscape("Simple Panel:"+actor.Email) + "?issuer=Simple%20Panel&secret=" + text}, nil
}

// ConfirmTwoFactor turns two-factor sign-in on, ends the user's other sessions
// and returns recovery codes, which are not stored readably.
func (s *Service) ConfirmTwoFactor(ctx context.Context, actor Actor, token, code string) (codes []string, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var sealed []byte
		var enabled bool
		if err := tx.QueryRow(ctx, `SELECT totp_secret, totp_enabled FROM users WHERE id = $1 FOR UPDATE`, actor.ID).Scan(&sealed, &enabled); err != nil {
			return err
		}
		if enabled {
			return ErrTwoFactorOn
		} else if sealed == nil {
			return ErrTwoFactorOff
		}
		key, err := s.secrets.Open(sealed, secretContext(actor.ID))
		if err != nil {
			return err
		}
		step, ok := matchTOTP(key, cleanCode(code), time.Now())
		if !ok {
			return errWrongCode
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET totp_enabled = true, totp_last_step = $2, totp_failures = 0 WHERE id = $1`, actor.ID, step); err != nil {
			return err
		}
		for range recoveryCount {
			c := rand.Text()[:16] // 80 random bits
			codes = append(codes, c[:4]+"-"+c[4:8]+"-"+c[8:12]+"-"+c[12:])
			if _, err := tx.Exec(ctx, `INSERT INTO recovery_codes (user_id, code_hash) VALUES ($1, $2)`, actor.ID, hashToken(c)); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1 AND token_hash <> $2`, actor.ID, hashToken(token)); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{ActorID: &actor.ID, Action: "two_factor.enable", TargetType: "user", TargetID: &actor.ID, IP: actor.IP})
	})
	if err != nil {
		return nil, err
	}
	return codes, nil
}

// DisableTwoFactor needs both factors, so a stolen session is not enough.
func (s *Service) DisableTwoFactor(ctx context.Context, actor Actor, password, code string) error {
	if err := s.checkOwnPassword(ctx, actor.ID, password); err != nil {
		return err
	}
	var refused error
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) (err error) {
		var enabled bool
		if err := tx.QueryRow(ctx, `SELECT totp_enabled FROM users WHERE id = $1 FOR UPDATE`, actor.ID).Scan(&enabled); err != nil {
			return err
		}
		if !enabled {
			return ErrTwoFactorOff
		}
		if refused, err = s.useCode(ctx, tx, actor.ID, code); err != nil || refused != nil {
			return err // a wrong guess must be committed to be counted
		}
		return clearTwoFactor(ctx, tx, &actor.ID, actor.IP, actor.ID, "two_factor.disable")
	})
	return errors.Join(err, refused)
}

// ResetTwoFactor turns it off for someone who lost their device and codes.
func (s *Service) ResetTwoFactor(ctx context.Context, actor Actor, id int64) error {
	if actor.ID == id {
		return ErrOwnAccount
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var role Role
		var enabled bool
		err := tx.QueryRow(ctx, `SELECT role, totp_enabled FROM users WHERE id = $1 FOR UPDATE`, id).Scan(&role, &enabled)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if !actor.Role.Can(ManageUsers) || !actor.Role.canAssign(role) {
			return ErrForbidden
		}
		if !enabled {
			return ErrTwoFactorOff
		}
		return clearTwoFactor(ctx, tx, &actor.ID, actor.IP, id, "two_factor.reset")
	})
}

// ResetTwoFactorByEmail is only for the command line.
func (s *Service) ResetTwoFactorByEmail(ctx context.Context, email string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `SELECT id FROM users WHERE lower(email) = lower($1) FOR UPDATE`, strings.TrimSpace(email)).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		return clearTwoFactor(ctx, tx, nil, netip.Addr{}, id, "two_factor.reset")
	})
}

func clearTwoFactor(ctx context.Context, tx pgx.Tx, actorID *int64, ip netip.Addr, id int64, action string) error {
	if _, err := tx.Exec(ctx, `UPDATE users SET totp_enabled = false, totp_secret = NULL, totp_failures = 0 WHERE id = $1`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM recovery_codes WHERE user_id = $1`, id); err != nil {
		return err
	}
	return audit.Write(ctx, tx, audit.Entry{ActorID: actorID, Action: action, TargetType: "user", TargetID: &id, IP: ip})
}

// useCode spends an authenticator or recovery code. The caller must hold a lock
// on the user and commit even when the code is refused, or guesses would not be
// counted. The count is per account, because an attacker can change address.
func (s *Service) useCode(ctx context.Context, tx pgx.Tx, id int64, code string) (refused, err error) {
	code = cleanCode(code)
	if len(code) != 6 {
		// Recovery codes cannot be guessed, so they also work while locked out.
		tag, err := tx.Exec(ctx, `DELETE FROM recovery_codes WHERE user_id = $1 AND code_hash = $2`, id, hashToken(code))
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() == 0 {
			return errWrongCode, nil
		}
		return nil, nil
	}
	var sealed []byte
	var last int64
	var failures int
	if err := tx.QueryRow(ctx, `SELECT totp_secret, totp_last_step,
			CASE WHEN totp_failed_at > now() - make_interval(secs => $2) THEN totp_failures ELSE 0 END
		FROM users WHERE id = $1`, id, guessWindow.Seconds()).Scan(&sealed, &last, &failures); err != nil {
		return nil, err
	}
	if failures >= maxCodeGuesses {
		return ErrTooManyCodes, nil
	}
	key, err := s.secrets.Open(sealed, secretContext(id))
	if err != nil {
		return nil, err
	}
	if step, ok := matchTOTP(key, code, time.Now()); ok && step > last {
		_, err := tx.Exec(ctx, `UPDATE users SET totp_last_step = $2, totp_failures = 0 WHERE id = $1`, id, step)
		return nil, err
	}
	_, err = tx.Exec(ctx, `UPDATE users SET totp_failures = $2, totp_failed_at = now() WHERE id = $1`, id, failures+1)
	return errWrongCode, err
}
