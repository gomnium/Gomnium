// Package smtp submits prepared messages using explicit TLS policy. Each Send
// owns one connection, closed before return. Transport is concurrent and needs no
// Close. There is no import-time I/O, connection pool or credential logging.
package smtp

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/textproto"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gomnium/gomnium/mailer"
	protocol "github.com/wneessen/go-mail/smtp"
)

type TLSMode string

const (
	STARTTLS    TLSMode = "starttls" // default; extension required
	ImplicitTLS TLSMode = "implicit"
	Plaintext   TLSMode = "plaintext" // explicit trusted unauthenticated relay only
)

// AuthMechanism is explicit; no mechanism fallback occurs. Both require TLS.
type AuthMechanism string

const (
	AuthPlain AuthMechanism = "PLAIN"
	AuthLogin AuthMechanism = "LOGIN"
)

type Options struct {
	Host           string
	Port           int           // default 587; TLS mode never inferred from port
	AuthMechanism  AuthMechanism // default AuthPlain; AuthLogin must be advertised by server
	Username       string
	Password       string
	TLSMode        TLSMode
	TLSConfig      *tls.Config   // cloned; insecure verification and TLS <1.2 rejected
	ConnectTimeout time.Duration // default 10s
	SendTimeout    time.Duration // default 30s, absolute overall Send bound
}
type Transport struct {
	o   Options
	tls *tls.Config
}

func New(o Options) (*Transport, error) {
	if o.Host == "" || len(o.Host) > 253 || strings.ContainsAny(o.Host, "/\\") || strings.ContainsFunc(o.Host, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) || o.ConnectTimeout < 0 || o.SendTimeout < 0 || (o.Username == "") != (o.Password == "") {
		return nil, mailer.ErrInvalid
	}
	if o.AuthMechanism == "" {
		o.AuthMechanism = AuthPlain
	}
	if o.AuthMechanism != AuthPlain && o.AuthMechanism != AuthLogin {
		return nil, mailer.ErrInvalid
	}
	if o.Port == 0 {
		o.Port = 587
	}
	if o.Port < 1 || o.Port > 65535 {
		return nil, mailer.ErrInvalid
	}
	if o.TLSMode == "" {
		o.TLSMode = STARTTLS
	}
	if o.TLSMode != STARTTLS && o.TLSMode != ImplicitTLS && o.TLSMode != Plaintext {
		return nil, mailer.ErrInvalid
	}
	if o.TLSMode == Plaintext && o.Username != "" {
		return nil, mailer.ErrInvalid
	}
	if o.ConnectTimeout == 0 {
		o.ConnectTimeout = 10 * time.Second
	}
	if o.SendTimeout == 0 {
		o.SendTimeout = 30 * time.Second
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: o.Host}
	if o.TLSConfig != nil {
		cfg = o.TLSConfig.Clone()
		if cfg.InsecureSkipVerify || cfg.MinVersion != 0 && cfg.MinVersion < tls.VersionTLS12 || cfg.MaxVersion != 0 && cfg.MaxVersion < tls.VersionTLS12 || cfg.ServerName != "" && cfg.ServerName != o.Host {
			return nil, mailer.ErrInvalid
		}
		cfg.MinVersion = max(cfg.MinVersion, tls.VersionTLS12)
		cfg.ServerName = o.Host
	}
	o.TLSConfig = nil
	return &Transport{o: o, tls: cfg}, nil
}
func classify(ctx context.Context, e error, uncertain bool, kind mailer.FailureKind) error {
	if e == nil {
		return nil
	}
	var reply *textproto.Error
	if errors.As(e, &reply) {
		if reply.Code >= 400 && reply.Code < 500 {
			kind = mailer.Transient
		} else {
			kind = mailer.Permanent
		}
		return &mailer.Failure{Kind: kind, Code: reply.Code}
	}
	if uncertain {
		return &mailer.Failure{Kind: mailer.Uncertain}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return &mailer.Failure{Kind: kind}
}
func (t *Transport) Send(ctx context.Context, d mailer.Delivery) error {
	if t == nil || t.tls == nil || ctx == nil || d.From == "" || len(d.Recipients) == 0 || len(d.Data) == 0 {
		return mailer.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, t.o.SendTimeout)
	defer cancel()
	dial := net.Dialer{Timeout: t.o.ConnectTimeout}
	conn, e := dial.DialContext(ctx, "tcp", net.JoinHostPort(t.o.Host, strconv.Itoa(t.o.Port)))
	if e != nil {
		return classify(ctx, e, false, mailer.Transient)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if e = conn.SetDeadline(deadline); e != nil {
		return classify(ctx, e, false, mailer.Transient)
	}
	var socket net.Conn = conn
	if t.o.TLSMode == ImplicitTLS {
		secure := tls.Client(conn, t.tls)
		if e = secure.HandshakeContext(ctx); e != nil {
			return classify(ctx, e, false, mailer.Security)
		}
		socket = secure
	}
	c, e := protocol.NewClient(socket, t.o.Host)
	if e != nil {
		return classify(ctx, e, false, mailer.Transient)
	}
	defer c.Close()
	if t.o.TLSMode == STARTTLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return &mailer.Failure{Kind: mailer.Security}
		}
		if e = c.StartTLS(t.tls); e != nil {
			return classify(ctx, e, false, mailer.Security)
		}
	}
	if t.o.Username != "" {
		if _, ok := c.TLSConnectionState(); !ok {
			return &mailer.Failure{Kind: mailer.Security}
		}
		ok, mechanisms := c.Extension("AUTH")
		supported := false
		for _, name := range strings.Fields(mechanisms) {
			if strings.EqualFold(name, string(t.o.AuthMechanism)) {
				supported = true
			}
		}
		if !ok || !supported {
			return &mailer.Failure{Kind: mailer.Authentication}
		}
		var auth protocol.Auth = protocol.PlainAuth("", t.o.Username, t.o.Password, t.o.Host, false)
		if t.o.AuthMechanism == AuthLogin {
			auth = protocol.LoginAuth(t.o.Username, t.o.Password, t.o.Host, false)
		}
		if e = c.Auth(auth); e != nil {
			failure := classify(ctx, e, false, mailer.Transient)
			var f *mailer.Failure
			if errors.As(failure, &f) && f.Kind == mailer.Permanent {
				f.Kind = mailer.Authentication
			}
			return failure
		}
	}
	if e = c.Mail(d.From); e != nil {
		return classify(ctx, e, false, mailer.Transient)
	}
	for _, to := range d.Recipients {
		if e = c.Rcpt(to); e != nil {
			return classify(ctx, e, false, mailer.Transient)
		}
	}
	body, e := c.Data()
	if e != nil {
		return classify(ctx, e, false, mailer.Transient)
	}
	if _, e = io.Copy(body, bytes.NewReader(d.Data)); e != nil {
		return classify(ctx, e, true, mailer.Uncertain)
	}
	// DATA's final reply is the acceptance boundary. QUIT failure after this must
	// never turn successful submission into an apparent failure and duplicate retry.
	return classify(ctx, body.Close(), true, mailer.Uncertain)
}
