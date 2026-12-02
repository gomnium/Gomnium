// Package ldap authenticates against TLS-protected LDAP/Active Directory.
package ldap

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	directory "github.com/go-ldap/ldap/v3"
	"github.com/gomnium/gomnium/auth"
)

// Name is the canonical Registry mechanism namespace.
const Name = "ldap"

// Options describe one trusted directory. TLS is mandatory: ldap:// uses
// StartTLS, ldaps:// uses immediate TLS. TLS roots may be private PKI, but
// InsecureSkipVerify/custom verification callbacks and TLS <1.2 are rejected.
type Options struct {
	URL, Directory, BaseDN, BindDN, BindPassword, Filter, IdentityAttribute string
	ActiveDirectory                                                         bool
	Groups                                                                  bool
	TLS                                                                     *tls.Config
	Timeout                                                                 time.Duration
}
type connection interface {
	Bind(string, string) error
	Search(*directory.SearchRequest) (*directory.SearchResult, error)
	Close() error
}

// Provider is a TLS-protected directory credential verifier.
// Construct with New; methods may be called concurrently.
type Provider struct {
	o    Options
	dial func(context.Context) (connection, error)
}

var attribute = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9-]{0,63}$`)

func init() { auth.MustRegister(Name, func(o Options) (auth.Provider, error) { return New(o) }, nil) }

// New validates and copies provider configuration; imports never construct it.
func New(o Options) (*Provider, error) {
	u, e := url.Parse(o.URL)
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Path != "" || u.Scheme != "ldaps" && u.Scheme != "ldap" || o.Directory == "" || len(o.Directory) > 512 || o.BaseDN == "" || o.BindDN == "" || o.BindPassword == "" {
		return nil, auth.ErrConfiguration
	}
	if _, e = directory.ParseDN(o.BaseDN); e != nil {
		return nil, auth.ErrConfiguration
	}
	if _, e = directory.ParseDN(o.BindDN); e != nil {
		return nil, auth.ErrConfiguration
	}
	if o.Filter == "" {
		if o.ActiveDirectory {
			o.Filter = "(sAMAccountName={login})"
		} else {
			o.Filter = "(uid={login})"
		}
	}
	if strings.Count(o.Filter, "{login}") != 1 {
		return nil, auth.ErrConfiguration
	}
	if _, e = directory.CompileFilter(strings.ReplaceAll(o.Filter, "{login}", "test")); e != nil {
		return nil, auth.ErrConfiguration
	}
	if o.IdentityAttribute == "" {
		if o.ActiveDirectory {
			o.IdentityAttribute = "objectGUID"
		} else {
			o.IdentityAttribute = "entryUUID"
		}
	}
	if !attribute.MatchString(o.IdentityAttribute) || o.ActiveDirectory && o.IdentityAttribute != "objectGUID" {
		return nil, auth.ErrConfiguration
	}
	if o.Timeout == 0 {
		o.Timeout = 5 * time.Second
	}
	if o.Timeout < time.Millisecond || o.Timeout > 30*time.Second {
		return nil, auth.ErrConfiguration
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: u.Hostname()}
	if o.TLS != nil {
		config = o.TLS.Clone()
		if config.InsecureSkipVerify || config.VerifyConnection != nil || config.VerifyPeerCertificate != nil || config.MinVersion != 0 && config.MinVersion < tls.VersionTLS12 || config.ServerName != "" && config.ServerName != u.Hostname() {
			return nil, auth.ErrConfiguration
		}
		config.ServerName = u.Hostname()
		if config.MinVersion == 0 {
			config.MinVersion = tls.VersionTLS12
		}
		if config.RootCAs != nil {
			config.RootCAs = config.RootCAs.Clone()
		}
	}
	o.TLS = config
	p := &Provider{o: o}
	p.dial = func(ctx context.Context) (connection, error) {
		port := u.Port()
		if port == "" {
			port = "389"
			if u.Scheme == "ldaps" {
				port = "636"
			}
		}
		raw, e := (&net.Dialer{Timeout: o.Timeout}).DialContext(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
		if e != nil {
			return nil, auth.ErrUnavailable
		}
		deadline, _ := ctx.Deadline()
		_ = raw.SetDeadline(deadline)
		if u.Scheme == "ldaps" {
			secure := tls.Client(raw, config)
			if e = secure.HandshakeContext(ctx); e != nil {
				raw.Close()
				return nil, auth.ErrUnavailable
			}
			raw = secure
		}
		c := directory.NewConn(raw, u.Scheme == "ldaps")
		c.Start()
		c.SetTimeout(o.Timeout)
		if u.Scheme == "ldap" {
			if e = c.StartTLS(config); e != nil {
				c.Close()
				return nil, auth.ErrUnavailable
			}
		}
		return c, nil
	}
	return p, nil
}
func (*Provider) Name() string { return Name }
func (p *Provider) Verify(ctx context.Context, credentials auth.Credentials) (auth.Claims, error) {
	if credentials.Identifier == "" || len(credentials.Identifier) > 512 || credentials.Password == "" || len(credentials.Password) > 1024 {
		return auth.Claims{}, auth.ErrCredentials
	}
	ctx, cancel := context.WithTimeout(ctx, p.o.Timeout)
	defer cancel()
	c, e := p.dial(ctx)
	if e != nil {
		return auth.Claims{}, auth.ErrUnavailable
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if e = c.Bind(p.o.BindDN, p.o.BindPassword); e != nil {
		return auth.Claims{}, auth.ErrUnavailable
	}
	attrs := []string{p.o.IdentityAttribute, "mail", "displayName"}
	if p.o.ActiveDirectory {
		attrs = append(attrs, "userAccountControl")
	}
	if p.o.Groups {
		attrs = append(attrs, "memberOf")
	}
	request := directory.NewSearchRequest(p.o.BaseDN, directory.ScopeWholeSubtree, directory.NeverDerefAliases, 2, int(p.o.Timeout/time.Second)+1, false, strings.ReplaceAll(p.o.Filter, "{login}", directory.EscapeFilter(credentials.Identifier)), attrs, nil)
	result, e := c.Search(request)
	if e != nil {
		return auth.Claims{}, auth.ErrUnavailable
	}
	if result == nil || len(result.Referrals) > 0 || len(result.Entries) != 1 {
		return auth.Claims{}, auth.ErrCredentials
	}
	entry := result.Entries[0]
	if entry == nil || entry.DN == "" {
		return auth.Claims{}, auth.ErrCredentials
	}
	if e = c.Bind(entry.DN, credentials.Password); e != nil {
		if directory.IsErrorWithCode(e, directory.LDAPResultInvalidCredentials) {
			return auth.Claims{}, auth.ErrCredentials
		}
		return auth.Claims{}, auth.ErrUnavailable
	}
	// Re-read the authenticated entry and compare immutable identifiers so a DN
	// reassignment between search and bind cannot authenticate the old identity.
	verified, readErr := c.Search(directory.NewSearchRequest(entry.DN, directory.ScopeBaseObject,
		directory.NeverDerefAliases, 2, int(p.o.Timeout/time.Second)+1, false,
		"(objectClass=*)", attrs, nil))
	if readErr != nil {
		return auth.Claims{}, auth.ErrUnavailable
	}
	if verified == nil || len(verified.Referrals) != 0 || len(verified.Entries) != 1 || verified.Entries[0] == nil {
		return auth.Claims{}, auth.ErrToken
	}
	originalIDs, verifiedIDs := entry.GetRawAttributeValues(p.o.IdentityAttribute), verified.Entries[0].GetRawAttributeValues(p.o.IdentityAttribute)
	if len(originalIDs) != 1 || len(verifiedIDs) != 1 || !bytes.Equal(originalIDs[0], verifiedIDs[0]) {
		return auth.Claims{}, auth.ErrToken
	}
	entry = verified.Entries[0]
	if p.o.ActiveDirectory {
		flags, e := strconv.ParseUint(entry.GetAttributeValue("userAccountControl"), 10, 32)
		if e != nil || flags&2 != 0 {
			return auth.Claims{}, auth.ErrCredentials
		}
	}
	values := entry.GetRawAttributeValues(p.o.IdentityAttribute)
	if len(values) != 1 {
		return auth.Claims{}, auth.ErrToken
	}
	subject := string(values[0])
	if p.o.ActiveDirectory {
		b := values[0]
		if len(b) != 16 {
			return auth.Claims{}, auth.ErrToken
		}
		subject = fmt.Sprintf("%08x-%04x-%04x-%x-%x", binary.LittleEndian.Uint32(b[0:4]), binary.LittleEndian.Uint16(b[4:6]), binary.LittleEndian.Uint16(b[6:8]), b[8:10], b[10:16])
	}
	profile := auth.Profile{Email: entry.GetAttributeValue("mail"), DisplayName: entry.GetAttributeValue("displayName")}
	if p.o.Groups {
		for _, a := range entry.Attributes {
			if strings.HasPrefix(strings.ToLower(a.Name), "memberof;range=") {
				return auth.Claims{}, auth.ErrUnavailable
			}
		}
		profile.Groups = entry.GetAttributeValues("memberOf")
	}
	claims := auth.Claims{Key: auth.Key{Provider: Name, Issuer: p.o.Directory, Subject: subject}, Profile: profile}
	if e = claims.Validate(); e != nil {
		return auth.Claims{}, e
	}
	return claims, nil
}
