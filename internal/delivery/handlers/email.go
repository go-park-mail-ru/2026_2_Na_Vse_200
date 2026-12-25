package handlers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"os"
	"strings"
	"sync"
	"time"

	"2026_2_Na_Vse_200/internal/auth"
	"2026_2_Na_Vse_200/internal/delivery/middleware"
	"2026_2_Na_Vse_200/pkg/validation"
	"github.com/jackc/pgx/v5/pgxpool"
)

type EmailService struct {
	Pool   *pgxpool.Pool
	mu     sync.Mutex
	limits map[string][]time.Time
}

func (s *EmailService) allow(key string, window time.Duration, limit int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if s.limits == nil {
		s.limits = make(map[string][]time.Time)
	}
	for k, times := range s.limits {
		if now.Sub(times[len(times)-1]) >= time.Hour {
			delete(s.limits, k)
		}
	}
	times := s.limits[key]
	for len(times) > 0 && now.Sub(times[0]) >= window {
		times = times[1:]
	}
	if len(times) >= limit {
		return false
	}
	s.limits[key] = append(times, now)
	return true
}

func (s *EmailService) status(w http.ResponseWriter, r *http.Request) {
	session, _ := middleware.SessionFromContext(r.Context())
	var verified bool
	if err := s.Pool.QueryRow(r.Context(), "SELECT email_verified_at IS NOT NULL FROM account WHERE id=$1", string(session.UserID)).Scan(&verified); err != nil {
		w.WriteHeader(500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprintf(w, `{"email_verified":%t}`, verified)
}

func (s *EmailService) handle(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email, Token string
		Password     string `json:"new_password"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in) != nil {
		w.WriteHeader(400)
		return
	}
	ctx := r.Context()
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	switch r.URL.Path {
	case "/api/v1/auth/email/resend":
		session, _ := middleware.SessionFromContext(ctx)
		var email string
		if err := s.Pool.QueryRow(ctx, "SELECT email FROM account WHERE id=$1 AND email_verified_at IS NULL", string(session.UserID)).Scan(&email); err != nil {
			w.WriteHeader(409)
			return
		}
		if !s.allow("verify:"+host, time.Hour, 10) || !s.allow("verify-address:"+email, time.Minute, 1) {
			w.WriteHeader(429)
			return
		}
		if !s.issue(ctx, email, "verify") {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(202)
	case "/api/v1/auth/password/forgot":
		email := validation.NormalizeEmail(in.Email)
		if !s.allow("reset:"+host, time.Hour, 10) {
			w.WriteHeader(429)
			return
		}
		form := validation.Signup(validation.SignupInput{Email: email})
		if _, bad := form.Fields["email"]; bad {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		// Only a token issued for a verified account starts the one-minute cooldown.
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			s.issue(ctx, email, "reset")
		}()
		w.WriteHeader(http.StatusAccepted)
	default:
		purpose := "verify"
		hash := ""
		if strings.HasSuffix(r.URL.Path, "/reset") {
			purpose = "reset"
			form := validation.Signup(validation.SignupInput{Password: in.Password})
			if _, bad := form.Fields["password"]; bad {
				w.WriteHeader(422)
				return
			}
			if !s.valid(ctx, in.Token, purpose) {
				w.WriteHeader(400)
				return
			}
			var err error
			hash, err = auth.NewBcryptHasher().Hash(form.Password)
			if err != nil {
				w.WriteHeader(422)
				return
			}
		}
		if !s.consume(ctx, in.Token, purpose, hash) {
			w.WriteHeader(400)
			return
		}
		w.WriteHeader(204)
	}
}

func digest(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func (s *EmailService) issue(ctx context.Context, email, purpose string) bool {
	var buf [32]byte
	rand.Read(buf[:])
	token := hex.EncodeToString(buf[:])
	path, title, ttl := "/verify-email", "Подтвердите почту", 86400
	if purpose == "reset" {
		path, title, ttl = "/reset-password", "Восстановление пароля", 1800
	}
	tag, err := s.Pool.Exec(ctx, `INSERT INTO email_token(account_id,email,purpose,digest,expires)
 SELECT id,email,$2,$3,now()+make_interval(secs=>$4) FROM account
 WHERE email=$1 AND system_key IS NULL AND (email_verified_at IS NOT NULL)=($2='reset') FOR UPDATE
 ON CONFLICT(account_id,purpose) DO UPDATE SET digest=excluded.digest,email=excluded.email,issued=now(),expires=excluded.expires
 WHERE email_token.issued<=now()-interval '1 minute'`, email, purpose, digest(token), ttl)
	if err != nil {
		log.Printf("email: token issue failed (%s, %T)", purpose, err)
		return false
	}
	if tag.RowsAffected() != 1 {
		return false
	}
	if err := deliver(email, title, path+"#"+token); err != nil {
		log.Printf("email: delivery failed (%s, %T)", purpose, err)
		return false
	}
	return true
}

const tokenQuery = `SELECT a.id::text FROM account a JOIN email_token t ON t.account_id=a.id
 WHERE t.digest=$1 AND t.purpose=$2 AND t.email=a.email AND t.expires>clock_timestamp()
 AND (a.email_verified_at IS NOT NULL)=($2='reset')`

func (s *EmailService) valid(ctx context.Context, token, purpose string) bool {
	var id string
	return s.Pool.QueryRow(ctx, tokenQuery, digest(token), purpose).Scan(&id) == nil
}

func (s *EmailService) consume(ctx context.Context, token, purpose, hash string) bool {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return false
	}
	defer tx.Rollback(ctx)
	var id string
	if tx.QueryRow(ctx, tokenQuery+" FOR UPDATE OF a", digest(token), purpose).Scan(&id) != nil {
		return false
	}
	tag, err := tx.Exec(ctx, "DELETE FROM email_token WHERE digest=$1 AND expires>clock_timestamp()", digest(token))
	if err != nil {
		log.Printf("email: token issue failed (%s, %T)", purpose, err)
		return false
	}
	if tag.RowsAffected() != 1 {
		return false
	}
	if purpose == "verify" {
		_, err = tx.Exec(ctx, "UPDATE account SET email_verified_at=now() WHERE id=$1", id)
	} else {
		_, err = tx.Exec(ctx, "UPDATE account SET password_hash=$2,credential_version=credential_version+1 WHERE id=$1", id, hash)
	}
	return err == nil && tx.Commit(ctx) == nil
}

func deliver(to, title, path string) error {
	host, port, from, base := os.Getenv("SMTP_HOST"), os.Getenv("SMTP_PORT"), os.Getenv("SMTP_FROM"), strings.TrimRight(os.Getenv("PUBLIC_URL"), "/")
	if host == "" || from == "" || base == "" || strings.ContainsAny(to+from, "\r\n") {
		return fmt.Errorf("invalid mail configuration")
	}
	if port == "" {
		port = "587"
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), 4*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	return sendMail(conn, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}, port == "465", from, to, title, base+path)
}

func sendMail(conn net.Conn, config *tls.Config, implicit bool, from, to, title, link string) error {
	host := config.ServerName
	conn.SetDeadline(time.Now().Add(8 * time.Second))

	if implicit {
		conn = tls.Client(conn, config)
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer c.Close()
	if !implicit {
		if err = c.StartTLS(config); err != nil {
			return err
		}
	}
	if user := os.Getenv("SMTP_USER"); user != "" {
		if err = c.Auth(smtp.PlainAuth("", user, os.Getenv("SMTP_PASSWORD"), host)); err != nil {
			return err
		}
	}
	if err = c.Mail(from); err != nil {
		return err
	}
	if err = c.Rcpt(to); err != nil {
		return err
	}
	data, err := c.Data()
	if err != nil {
		return err
	}
	instructions := "Подтвердите адрес по ссылке ниже. Ссылка действует 24 часа."
	if strings.Contains(link, "/reset-password#") {
		instructions = "Перейдите по ссылке, чтобы задать новый пароль. Ссылка действует 30 минут."
	}
	subject := mime.QEncoding.Encode("UTF-8", "2une — "+title)
	if _, err = fmt.Fprintf(data, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s\r\n\r\n%s\r\n\r\nЕсли вы не запрашивали письмо, проигнорируйте его.\r\n", from, to, subject, instructions, link); err != nil {
		return err
	}
	return data.Close()
}
