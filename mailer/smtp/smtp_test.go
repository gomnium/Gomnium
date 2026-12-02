package smtp

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"github.com/gomnium/gomnium/mailer"
	"io"
	"net"
	"net/http/httptest"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

type fixture struct {
	implicit, starttls bool
	dropData           bool
	noAuth             bool
	mechanisms         string
	authenticated      bool
	reject, block      string
	code               int
	disconnect         bool
	tls                *tls.Config
	mu                 sync.Mutex
	commands           []string
	data               []byte
}

func certificate(t *testing.T) (*tls.Config, *tls.Config) {
	t.Helper()
	s := httptest.NewTLSServer(nil)
	defer s.Close()
	cert := s.TLS.Certificates[0]
	roots := x509.NewCertPool()
	roots.AddCert(s.Certificate())
	return &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}, &tls.Config{RootCAs: roots}
}
func serve(t *testing.T, f *fixture) (Options, func()) {
	t.Helper()
	server, client := certificate(t)
	f.tls = server
	l, e := net.Listen("tcp", "127.0.0.1:0")
	must(t, e)
	done := make(chan struct{})
	var conn net.Conn
	var connmu sync.Mutex
	go func() {
		defer close(done)
		c, e := l.Accept()
		if e != nil {
			return
		}
		connmu.Lock()
		conn = c
		connmu.Unlock()
		defer c.Close()
		if f.implicit {
			c = tls.Server(c, server)
		}
		p := textproto.NewConn(c)
		if f.block == "banner" {
			_, _ = io.Copy(io.Discard, c)
			return
		}
		if e = p.PrintfLine("220 localhost test"); e != nil {
			return
		}
		for {
			line, e := p.ReadLine()
			if e != nil {
				return
			}
			command := strings.Fields(line)
			if len(command) == 0 {
				return
			}
			verb := command[0]
			f.mu.Lock()
			f.commands = append(f.commands, verb)
			f.mu.Unlock()
			if f.block == verb {
				_, _ = io.Copy(io.Discard, c)
				return
			}
			if f.reject == verb {
				_ = p.PrintfLine("%d private server diagnostic", f.code)
				continue
			}
			switch verb {
			case "EHLO":
				if f.noAuth {
					_ = p.PrintfLine("250 localhost")
					continue
				}
				mechanisms := f.mechanisms
				if mechanisms == "" {
					mechanisms = "PLAIN"
				}
				if f.starttls {
					_ = p.PrintfLine("250-localhost\r\n250-STARTTLS\r\n250 AUTH %s", mechanisms)
				} else {
					_ = p.PrintfLine("250-localhost\r\n250 AUTH %s", mechanisms)
				}
			case "HELO":
				_ = p.PrintfLine("250 localhost")
			case "STARTTLS":
				_ = p.PrintfLine("220 upgrade")
				c = tls.Server(c, server)
				p = textproto.NewConn(c)
			case "AUTH":
				if len(command) < 2 {
					return
				}
				if command[1] == "LOGIN" {
					_ = p.PrintfLine("334 VXNlcm5hbWU6")
					if f.block == "LOGIN_USER" {
						_, _ = io.Copy(io.Discard, c)
						return
					}
					username, e := p.ReadLine()
					if e != nil {
						return
					}
					_ = p.PrintfLine("334 UGFzc3dvcmQ6")
					if f.block == "LOGIN_PASSWORD" {
						_, _ = io.Copy(io.Discard, c)
						return
					}
					password, e := p.ReadLine()
					if e != nil {
						return
					}
					user, ue := base64.StdEncoding.DecodeString(username)
					pass, pe := base64.StdEncoding.DecodeString(password)
					f.mu.Lock()
					f.authenticated = ue == nil && pe == nil && string(user) == "user" && string(pass) == "secret"
					f.mu.Unlock()
				} else if command[1] == "PLAIN" {
					f.mu.Lock()
					f.authenticated = true
					f.mu.Unlock()
				}
				_ = p.PrintfLine("235 authenticated")
			case "MAIL", "RCPT", "RSET":
				_ = p.PrintfLine("250 ok")
			case "DATA":
				_ = p.PrintfLine("354 send")
				if f.dropData {
					return
				}
				data, e := io.ReadAll(p.DotReader())
				if e != nil {
					return
				}
				f.mu.Lock()
				f.data = data
				f.mu.Unlock()
				if f.disconnect {
					return
				}
				if f.reject == "accepted" {
					_ = p.PrintfLine("%d private rejected after DATA", f.code)
				} else {
					_ = p.PrintfLine("250 queued")
				}
			case "QUIT":
				_ = p.PrintfLine("221 bye")
				return
			default:
				_ = p.PrintfLine("500 unknown")
			}
		}
	}()
	_, port, e := net.SplitHostPort(l.Addr().String())
	must(t, e)
	n, e := strconv.Atoi(port)
	must(t, e)
	cleanup := func() {
		_ = l.Close()
		connmu.Lock()
		if conn != nil {
			_ = conn.Close()
		}
		connmu.Unlock()
		<-done
	}
	t.Cleanup(cleanup)
	mode := Plaintext
	if f.implicit {
		mode = ImplicitTLS
	} else if f.starttls {
		mode = STARTTLS
	}
	return Options{Host: "127.0.0.1", Port: n, TLSMode: mode, TLSConfig: client, SendTimeout: time.Second}, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		if bytes.Contains(f.data, []byte("Bcc:")) {
			t.Error("Bcc disclosed")
		}
	}
}
func delivery() mailer.Delivery {
	return mailer.Delivery{From: "from@example.com", Recipients: []string{"one@example.com", "hidden@example.com"}, MessageID: "<test@example.com>", Data: []byte("From: from@example.com\r\nTo: one@example.com\r\nSubject: test\r\n\r\nbody\r\n")}
}
func kind(t *testing.T, e error, k mailer.FailureKind, code int) {
	t.Helper()
	var f *mailer.Failure
	if !errors.As(e, &f) || f.Kind != k || f.Code != code {
		t.Fatalf("got %v want %s/%d", e, k, code)
	}
	if strings.Contains(e.Error(), "private") {
		t.Fatal("unsafe error")
	}
}
func TestSMTPModesAndAcceptance(t *testing.T) {
	for _, mode := range []TLSMode{Plaintext, STARTTLS, ImplicitTLS} {
		t.Run(string(mode), func(t *testing.T) {
			f := &fixture{implicit: mode == ImplicitTLS, starttls: mode == STARTTLS}
			o, check := serve(t, f)
			if mode != Plaintext {
				o.Username = "user"
				o.Password = "secret"
			}
			s, e := New(o)
			must(t, e)
			must(t, s.Send(t.Context(), delivery()))
			check()
			f.mu.Lock()
			defer f.mu.Unlock()
			if !strings.Contains(string(f.data), "body") {
				t.Fatal("missing body")
			}
			if mode != Plaintext && !strings.Contains(strings.Join(f.commands, ","), "AUTH") {
				t.Fatal("no auth")
			}
		})
	}
}
func TestSMTPFailuresAndCancellation(t *testing.T) {
	for _, tc := range []struct {
		reject string
		code   int
		kind   mailer.FailureKind
	}{{"MAIL", 451, mailer.Transient}, {"RCPT", 550, mailer.Permanent}, {"DATA", 450, mailer.Transient}, {"accepted", 451, mailer.Transient}, {"accepted", 554, mailer.Permanent}, {"AUTH", 535, mailer.Authentication}, {"AUTH", 454, mailer.Transient}, {"EHLO", 550, mailer.Security}, {"STARTTLS", 454, mailer.Transient}} {
		t.Run(tc.reject+strconv.Itoa(tc.code), func(t *testing.T) {
			f := &fixture{starttls: true, reject: tc.reject, code: tc.code}
			o, _ := serve(t, f)
			if tc.reject == "AUTH" {
				o.Username = "user"
				o.Password = "secret"
			}
			s, e := New(o)
			must(t, e)
			code := tc.code
			if tc.kind == mailer.Security {
				code = 0
			}
			kind(t, s.Send(t.Context(), delivery()), tc.kind, code)
		})
	}
	f := &fixture{disconnect: true}
	o, _ := serve(t, f)
	s, e := New(o)
	must(t, e)
	kind(t, s.Send(t.Context(), delivery()), mailer.Uncertain, 0)
	for _, block := range []string{"banner", "MAIL"} {
		f := &fixture{block: block}
		o, _ := serve(t, f)
		o.SendTimeout = 15 * time.Millisecond
		s, e := New(o)
		must(t, e)
		e = s.Send(t.Context(), delivery())
		if !errors.Is(e, context.DeadlineExceeded) {
			kind(t, e, mailer.Transient, 0)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	want := s.Send(ctx, delivery())
	if !errors.Is(want, context.Canceled) {
		t.Fatal(want)
	}
	l, e := net.Listen("tcp", "127.0.0.1:0")
	must(t, e)
	_, port, _ := net.SplitHostPort(l.Addr().String())
	n, _ := strconv.Atoi(port)
	_ = l.Close()
	s, e = New(Options{Host: "127.0.0.1", Port: n})
	must(t, e)
	kind(t, s.Send(t.Context(), delivery()), mailer.Transient, 0)
}
func TestTLSRequiredAndVerified(t *testing.T) {
	f := &fixture{}
	o, _ := serve(t, f)
	o.TLSMode = STARTTLS
	o.Username = "user"
	o.Password = "secret"
	s, e := New(o)
	must(t, e)
	kind(t, s.Send(t.Context(), delivery()), mailer.Security, 0)
	f.mu.Lock()
	if strings.Contains(strings.Join(f.commands, ","), "AUTH") {
		t.Fatal("credentials sent")
	}
	f.mu.Unlock()
	for _, mode := range []TLSMode{ImplicitTLS, STARTTLS} {
		f := &fixture{implicit: mode == ImplicitTLS, starttls: mode == STARTTLS}
		o, _ := serve(t, f)
		o.TLSConfig = nil
		s, e := New(o)
		must(t, e)
		kind(t, s.Send(t.Context(), delivery()), mailer.Security, 0)
	}
}
func TestOptionsAndInvalidCalls(t *testing.T) {
	for _, o := range []Options{{}, {Host: "bad\n"}, {Host: "host", Port: -1}, {Host: "host", Port: 65536}, {Host: "host", TLSMode: "auto"}, {Host: "host", Username: "only"}, {Host: "host", Password: "only"}, {Host: "host", Username: "a", Password: "b", TLSMode: Plaintext}, {Host: "host", ConnectTimeout: -1}, {Host: "host", SendTimeout: -1}, {Host: "host", TLSConfig: &tls.Config{InsecureSkipVerify: true}}, {Host: "host", TLSConfig: &tls.Config{MinVersion: tls.VersionTLS11}}, {Host: "host", TLSConfig: &tls.Config{MaxVersion: tls.VersionTLS11}}, {Host: "host", TLSConfig: &tls.Config{ServerName: "other"}}} {
		if _, e := New(o); !errors.Is(e, mailer.ErrInvalid) {
			t.Fatal(o.Host, e)
		}
	}
	s, e := New(Options{Host: "host"})
	must(t, e)
	if s.o.Port != 587 || s.o.TLSMode != STARTTLS || s.o.ConnectTimeout != 10*time.Second {
		t.Fatal("defaults")
	}
	for _, d := range []mailer.Delivery{{}, {From: "from"}, {From: "from", Recipients: []string{"to"}}} {
		if e = s.Send(t.Context(), d); !errors.Is(e, mailer.ErrInvalid) {
			t.Fatal(e)
		}
	}
	if e = s.Send(nil, delivery()); !errors.Is(e, mailer.ErrInvalid) {
		t.Fatal(e)
	}
	var absent *Transport
	if e = absent.Send(t.Context(), delivery()); !errors.Is(e, mailer.ErrInvalid) {
		t.Fatal(e)
	}
	if classify(t.Context(), nil, false, mailer.Transient) != nil {
		t.Fatal("nil")
	}
	kind(t, classify(t.Context(), io.ErrUnexpectedEOF, true, mailer.Transient), mailer.Uncertain, 0)
}

func TestDataWriteFailureAndMissingAUTH(t *testing.T) {
	f := &fixture{dropData: true}
	o, _ := serve(t, f)
	s, e := New(o)
	must(t, e)
	d := delivery()
	d.Data = bytes.Repeat([]byte("x"), 4<<20)
	kind(t, s.Send(t.Context(), d), mailer.Uncertain, 0)
	f = &fixture{implicit: true, noAuth: true}
	o, _ = serve(t, f)
	o.Username = "user"
	o.Password = "secret"
	s, e = New(o)
	must(t, e)
	kind(t, s.Send(t.Context(), delivery()), mailer.Authentication, 0)
	var zero Transport
	if e = zero.Send(t.Context(), delivery()); !errors.Is(e, mailer.ErrInvalid) {
		t.Fatal(e)
	}
}
func TestConcurrentSMTPTransport(t *testing.T) {
	const n = 8
	addresses := make([]string, n)
	for i := range addresses {
		o, _ := serve(t, &fixture{})
		addresses[i] = net.JoinHostPort(o.Host, strconv.Itoa(o.Port))
	}
	l, e := net.Listen("tcp", "127.0.0.1:0")
	must(t, e)
	defer l.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		var handlers sync.WaitGroup
		defer handlers.Wait()
		for _, address := range addresses {
			c, e := l.Accept()
			if e != nil {
				return
			}
			handlers.Go(func() {
				defer c.Close()
				upstream, e := net.Dial("tcp", address)
				if e != nil {
					return
				}
				defer upstream.Close()
				copied := make(chan struct{})
				go func() { _, _ = io.Copy(c, upstream); close(copied) }()
				_, _ = io.Copy(upstream, c)
				_ = upstream.Close()
				<-copied
			})
		}
	}()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	number, e := strconv.Atoi(port)
	must(t, e)
	s, e := New(Options{Host: "127.0.0.1", Port: number, TLSMode: Plaintext})
	must(t, e)
	var sends sync.WaitGroup
	for i := 0; i < n; i++ {
		sends.Go(func() {
			if e := s.Send(t.Context(), delivery()); e != nil {
				t.Error(e)
			}
		})
	}
	sends.Wait()
	<-done
}

func TestExplicitLOGINCompatibility(t *testing.T) {
	for _, mode := range []TLSMode{STARTTLS, ImplicitTLS} {
		t.Run(string(mode), func(t *testing.T) {
			f := &fixture{starttls: mode == STARTTLS, implicit: mode == ImplicitTLS, mechanisms: "LOGIN"}
			o, _ := serve(t, f)
			o.Username = "user"
			o.Password = "secret"
			o.AuthMechanism = AuthLogin
			s, e := New(o)
			must(t, e)
			must(t, s.Send(t.Context(), delivery()))
			f.mu.Lock()
			defer f.mu.Unlock()
			if !f.authenticated {
				t.Fatal("LOGIN did not authenticate")
			}
		})
	}
	for _, mechanism := range []AuthMechanism{AuthPlain, AuthLogin} {
		other := "LOGIN"
		if mechanism == AuthLogin {
			other = "PLAIN"
		}
		f := &fixture{implicit: true, mechanisms: other}
		o, _ := serve(t, f)
		o.Username = "user"
		o.Password = "secret"
		o.AuthMechanism = mechanism
		s, e := New(o)
		must(t, e)
		kind(t, s.Send(t.Context(), delivery()), mailer.Authentication, 0)
		f.mu.Lock()
		if strings.Contains(strings.Join(f.commands, ","), "AUTH") {
			t.Error("unadvertised auth attempted")
		}
		f.mu.Unlock()
	}
	for _, stage := range []string{"LOGIN_USER", "LOGIN_PASSWORD"} {
		f := &fixture{implicit: true, mechanisms: "PLAIN LOGIN", block: stage}
		o, _ := serve(t, f)
		o.Username = "user"
		o.Password = "secret"
		o.AuthMechanism = AuthLogin
		o.SendTimeout = 100 * time.Millisecond
		s, e := New(o)
		must(t, e)
		e = s.Send(t.Context(), delivery())
		if !errors.Is(e, context.DeadlineExceeded) {
			kind(t, e, mailer.Transient, 0)
		}
	}
	f := &fixture{implicit: true, mechanisms: "LOGIN", reject: "AUTH", code: 535}
	o, _ := serve(t, f)
	o.Username = "user"
	o.Password = "secret"
	o.AuthMechanism = AuthLogin
	s, e := New(o)
	must(t, e)
	kind(t, s.Send(t.Context(), delivery()), mailer.Authentication, 535)
	f = &fixture{mechanisms: "LOGIN"}
	o, _ = serve(t, f)
	o.TLSMode = STARTTLS
	o.Username = "user"
	o.Password = "secret"
	o.AuthMechanism = AuthLogin
	s, e = New(o)
	must(t, e)
	kind(t, s.Send(t.Context(), delivery()), mailer.Security, 0)
	for _, options := range []Options{{Host: "example.com", AuthMechanism: "AUTO"}, {Host: "localhost", TLSMode: Plaintext, Username: "user", Password: "secret", AuthMechanism: AuthLogin}} {
		_, e = New(options)
		if !errors.Is(e, mailer.ErrInvalid) {
			t.Fatal(e)
		}
	}
}
