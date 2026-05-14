package natsclient

import (
	"errors"
	"os"
	"sync"
	"time"

	"github.com/nats-io/nats.go"
)

// ErrOffline is returned when no NATS connection is configured.
// Callers treat this as "no client available" -- pages with NATS-backed
// sources show transient/missing badges, but the rest of the site works.
var ErrOffline = errors.New("nats: offline (no NATS auth/URL configured)")

// connectionName is the value reported to nats-server logs and JSZ as
// the client's `name`. Stable per build so operators can grep server
// logs for activity from this binary.
const connectionName = "nats-portal"

// ResolveAuth combines, in priority order:
//
//  1. NATS context (if name != "" and the file exists)
//  2. NATS_CONTEXT env (if no -context flag was given)
//  3. Explicit flag values (URL, creds, nkey, user, password, token)
//  4. NATS_URL env (only fills URL if still empty)
//
// All NATS auth modes the underlying nats.go supports are reachable
// through these inputs: JWT (-creds), nkey seed (-nkey), user/password,
// token, and TLS via the context's cert/key/ca fields. Anonymous
// connections work too -- just supply a URL and no credentials.
func ResolveAuth(contextName, url, creds, nkey, user, password, token string) (Auth, error) {
	if contextName == "" {
		contextName = os.Getenv("NATS_CONTEXT")
	}
	auth := Auth{}
	if contextName != "" {
		var err error
		auth, err = LoadContext(contextName)
		if err != nil {
			return Auth{}, err
		}
	}
	auth = auth.MergeFlags(url, creds, nkey, user, password, token)
	if auth.URL == "" {
		auth.URL = os.Getenv("NATS_URL")
	}
	return auth, nil
}

// Client is a lazily-connecting NATS client. Concurrent callers share
// the underlying connection. Connection failure is sticky for the
// caller of Conn() but the next call retries.
type Client struct {
	auth Auth
	mu   sync.Mutex
	nc   *nats.Conn
}

// New returns an unconnected Client. Connection happens on first Conn().
func New(auth Auth) *Client { return &Client{auth: auth} }

// Available reports whether a Conn() attempt would even try to connect.
// False means the binary was started with no NATS configuration; pages
// with NATS sources show transient/missing badges and the rest of the
// site keeps working.
func (c *Client) Available() bool { return c.auth.Configured() }

// Auth returns the resolved Auth used by this client. Useful for logs.
func (c *Client) Auth() Auth { return c.auth }

// Conn returns the connected nats.Conn or ErrOffline / connect error.
// Reconnects automatically via nats.go's built-in reconnect logic.
func (c *Client) Conn() (*nats.Conn, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.nc != nil && !c.nc.IsClosed() {
		return c.nc, nil
	}
	if !c.auth.Configured() {
		return nil, ErrOffline
	}
	opts, err := c.auth.Options(connectionName)
	if err != nil {
		return nil, err
	}
	opts = append(
		opts,
		nats.MaxReconnects(-1),
		nats.ReconnectWait(2*time.Second),
	)
	nc, err := nats.Connect(c.auth.URL, opts...)
	if err != nil {
		return nil, err
	}
	c.nc = nc
	return nc, nil
}

// Close drains and closes the underlying connection if any.
func (c *Client) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.nc != nil {
		_ = c.nc.Drain()
		c.nc = nil
	}
}
