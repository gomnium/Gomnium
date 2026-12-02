package ldap

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	ber "github.com/go-asn1-ber/asn1-ber"
	directory "github.com/go-ldap/ldap/v3"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/authtest"
	"github.com/gomnium/gomnium/auth/internal/testing/memstore"
)

type fake struct {
	result *directory.SearchResult
	binds  int
	mode   string
	closed bool
	filter string
}

func (f *fake) Bind(dn, password string) error {
	f.binds++
	if f.mode == "service" && f.binds == 1 || f.mode == "network" {
		return errors.New("secret")
	}
	if password == "wrong" {
		return directory.NewError(directory.LDAPResultInvalidCredentials, errors.New("secret"))
	}
	return nil
}
func (f *fake) Search(r *directory.SearchRequest) (*directory.SearchResult, error) {
	if f.filter == "" {
		f.filter = r.Filter
	}
	if r.SizeLimit != 2 || r.DerefAliases != directory.NeverDerefAliases {
		panic("unbounded search")
	}
	if f.mode == "read-failure" && r.Scope == directory.ScopeBaseObject {
		return nil, errors.New("unavailable")
	}
	if f.mode == "changed-id" && r.Scope == directory.ScopeBaseObject {
		return &directory.SearchResult{Entries: []*directory.Entry{directory.NewEntry("cn=user", map[string][]string{"entryUUID": {"different"}})}}, nil
	}
	if f.mode == "search" {
		return nil, errors.New("secret")
	}
	return f.result, nil
}
func (f *fake) Close() error { f.closed = true; return nil }
func options() Options {
	return Options{URL: "ldaps://directory.example", Directory: "corp", BaseDN: "dc=example,dc=test", BindDN: "cn=reader,dc=example,dc=test", BindPassword: "secret"}
}
func entry() *directory.Entry {
	return directory.NewEntry("cn=user,dc=example,dc=test", map[string][]string{"entryUUID": {"stable"}, "mail": {"email@example.test"}, "displayName": {"User"}, "memberOf": {"cn=group"}})
}
func TestContract(t *testing.T) {
	authtest.Credentials(t, func(t *testing.T) (auth.CredentialProvider, auth.Credentials, auth.Credentials, auth.Key) {
		p, e := New(options())
		if e != nil {
			t.Fatal(e)
		}
		p.dial = func(context.Context) (connection, error) {
			return &fake{result: &directory.SearchResult{Entries: []*directory.Entry{entry()}}}, nil
		}
		return p, auth.Credentials{Identifier: "name", Password: "password"}, auth.Credentials{Identifier: "name", Password: "wrong"}, auth.Key{Provider: "ldap", Issuer: "corp", Subject: "stable"}
	})
}
func TestDirectory(t *testing.T) {
	for _, mode := range []string{"", "service", "network", "search", "duplicate", "missing", "referral", "guid", "disabled", "badflags", "groups", "ranged", "empty-id", "multiple-id", "dial", "changed-id", "read-failure"} {
		t.Run(mode, func(t *testing.T) {
			o := options()
			o.Groups = true
			if mode == "guid" || mode == "disabled" || mode == "badflags" {
				o.ActiveDirectory = true
			}
			p, e := New(o)
			if e != nil {
				t.Fatal(e)
			}
			f := &fake{mode: mode, result: &directory.SearchResult{Entries: []*directory.Entry{entry()}}}
			switch mode {
			case "duplicate":
				f.result.Entries = append(f.result.Entries, entry())
			case "missing":
				f.result.Entries = nil
			case "referral":
				f.result.Referrals = []string{"ldap://evil"}
			case "guid":
				f.result.Entries = []*directory.Entry{directory.NewEntry("cn=u", map[string][]string{"objectGUID": {string([]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16})}, "userAccountControl": {"512"}})}
			case "disabled":
				f.result.Entries[0].Attributes = append(f.result.Entries[0].Attributes, &directory.EntryAttribute{Name: "userAccountControl", Values: []string{"514"}})
			case "ranged":
				f.result.Entries[0].Attributes = append(f.result.Entries[0].Attributes, &directory.EntryAttribute{Name: "memberOf;range=0-1499"})
			case "empty-id":
				f.result.Entries[0] = directory.NewEntry("cn=u", map[string][]string{})
			case "multiple-id":
				f.result.Entries[0] = directory.NewEntry("cn=u", map[string][]string{"entryUUID": {"a", "b"}})
			}
			p.dial = func(context.Context) (connection, error) {
				if mode == "dial" {
					return nil, errors.New("secret")
				}
				return f, nil
			}
			c, e := p.Verify(context.Background(), auth.Credentials{Identifier: "*)(uid=*)", Password: "password"})
			success := mode == "" || mode == "groups" || mode == "guid"
			if success {
				if e != nil || c.Validate() != nil {
					t.Fatal(e)
				}
				if mode == "guid" && c.Key.Subject != "04030201-0605-0807-090a-0b0c0d0e0f10" {
					t.Fatal(c.Key.Subject)
				}
			} else if e == nil {
				t.Fatal("accepted")
			}
			if mode != "dial" && !f.closed {
				t.Fatal("connection leaked")
			}
			if f.filter != "" && strings.Contains(f.filter, "*)(uid=*)") {
				t.Fatal("injection")
			}
		})
	}
}
func TestConfiguration(t *testing.T) {
	for _, mutate := range []func(*Options){func(o *Options) { o.URL = "ldap://host/path" }, func(o *Options) { o.URL = "http://host" }, func(o *Options) { o.Directory = "" }, func(o *Options) { o.BindPassword = "" }, func(o *Options) { o.BaseDN = "bad" }, func(o *Options) { o.BindDN = "bad" }, func(o *Options) { o.Filter = "(uid=x)" }, func(o *Options) { o.Filter = "invalid{login}" }, func(o *Options) { o.IdentityAttribute = "bad)" }, func(o *Options) { o.Timeout = -1 }, func(o *Options) { o.Timeout = time.Hour }, func(o *Options) { o.TLS = &tls.Config{InsecureSkipVerify: true} }, func(o *Options) { o.TLS = &tls.Config{MinVersion: tls.VersionTLS10} }, func(o *Options) { o.TLS = &tls.Config{ServerName: "other"} }, func(o *Options) { o.ActiveDirectory = true; o.IdentityAttribute = "mail" }} {
		o := options()
		mutate(&o)
		if _, e := New(o); !errors.Is(e, auth.ErrConfiguration) {
			t.Fatal(e)
		}
	}
	o := options()
	o.URL = "ldap://directory.example"
	o.TLS = &tls.Config{}
	p, e := New(o)
	if e != nil {
		t.Fatal(e)
	}
	if p.Name() != "ldap" {
		t.Fatal("name")
	}
	for _, c := range []auth.Credentials{{}, {Identifier: "user", Password: ""}, {Identifier: strings.Repeat("x", 513), Password: "password"}} {
		if _, e = p.Verify(context.Background(), c); !errors.Is(e, auth.ErrCredentials) {
			t.Fatal(e)
		}
	}
	o.URL = "ldaps://127.0.0.1:1"
	p, _ = New(o)
	if _, e = p.Verify(context.Background(), auth.Credentials{Identifier: "user", Password: "password"}); !errors.Is(e, auth.ErrUnavailable) {
		t.Fatal(e)
	}
}

func TestTLSConnections(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	o := options()
	o.URL = strings.Replace(server.URL, "https://", "ldaps://", 1)
	o.TLS = &tls.Config{RootCAs: roots}
	p, e := New(o)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	c, e := p.dial(ctx)
	if e != nil {
		t.Fatal("LDAPS", e)
	}
	c.Close()
	o.TLS = nil
	p, _ = New(o)
	if _, e = p.dial(ctx); e == nil {
		t.Fatal("untrusted certificate")
	}
	o.TLS = &tls.Config{RootCAs: roots}
	p, _ = New(o)
	cancelled, stop := context.WithCancel(context.Background())
	stop()
	if _, e = p.dial(cancelled); e == nil {
		t.Fatal("cancelled dial")
	}
	for _, accept := range []bool{true, false} {
		listener, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			conn, e := listener.Accept()
			if e != nil {
				return
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(time.Second))
			packet, e := ber.ReadPacket(conn)
			if e != nil {
				return
			}
			if !accept {
				return
			}
			response := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "")
			response.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagInteger, packet.Children[0].Value, ""))
			result := ber.Encode(ber.ClassApplication, ber.TypeConstructed, 24, nil, "")
			result.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagEnumerated, 0, ""))
			result.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, "", ""))
			result.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, "", ""))
			response.AppendChild(result)
			conn.Write(response.Bytes())
			secure := tls.Server(conn, &tls.Config{Certificates: server.TLS.Certificates, MinVersion: tls.VersionTLS12})
			if secure.Handshake() != nil {
				return
			}
			var b [1]byte
			secure.Read(b[:])
		}()
		o.URL = "ldap://" + listener.Addr().String()
		o.TLS = &tls.Config{RootCAs: roots}
		p, e = New(o)
		if e != nil {
			t.Fatal(e)
		}
		c, e := p.dial(ctx)
		if accept {
			if e != nil {
				t.Fatal("StartTLS", e)
			}
			c.Close()
		} else if e == nil {
			c.Close()
			t.Fatal("StartTLS downgrade accepted")
		}
		listener.Close()
		<-done
	}
}

func TestLinkDirectoryIdentity(t *testing.T) {
	ctx := context.Background()
	store := memstore.New()
	store.Add("42", "demo", "test-only-unused-hash")
	tx, _ := auth.NewMemoryTransactions(4)
	service, _ := auth.NewService(auth.Options{Store: store, Transactions: tx})
	current, e := service.Resume(ctx, auth.SessionRecord{UserID: "42", Key: auth.Key{Provider: "local", Issuer: "local", Subject: "42"}, AuthenticatedAt: time.Now()})
	if e != nil {
		t.Fatal(e)
	}
	p, e := New(options())
	if e != nil {
		t.Fatal(e)
	}
	p.dial = func(context.Context) (connection, error) {
		return &fake{result: &directory.SearchResult{Entries: []*directory.Entry{entry()}}}, nil
	}
	if e = service.LinkCredentials(ctx, current, p, auth.Credentials{Identifier: "directory-user", Password: "test-password"}); e != nil {
		t.Fatal(e)
	}
	user, e := store.Find(ctx, auth.Key{Provider: "ldap", Issuer: "corp", Subject: "stable"})
	if e != nil || user.ID != "42" {
		t.Fatal("directory link", e)
	}
	if e = service.LinkCredentials(ctx, current, p, auth.Credentials{Identifier: "directory-user", Password: "test-password"}); !errors.Is(e, auth.ErrConflict) {
		t.Fatal("duplicate", e)
	}
}

func TestLDAPOnlyService(t *testing.T) {
	ctx := context.Background()
	store := memstore.New()
	claims := auth.Claims{Key: auth.Key{Provider: "ldap", Issuer: "corp", Subject: "stable"}}
	user, err := store.Provision(ctx, claims)
	if err != nil {
		t.Fatal(err)
	}
	p, err := New(options())
	if err != nil {
		t.Fatal(err)
	}
	p.dial = func(context.Context) (connection, error) {
		return &fake{result: &directory.SearchResult{Entries: []*directory.Entry{entry()}}}, nil
	}
	service, err := auth.NewService(auth.Options{Store: store})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := service.Authenticate(ctx, p, auth.Credentials{Identifier: "directory-user", Password: "test-password"})
	if err != nil || principal.User() != user {
		t.Fatal(err)
	}
}
