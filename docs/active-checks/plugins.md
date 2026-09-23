# Plugin Reference

Each active check uses a built-in plugin. This page documents the configuration, target format, and behavior of each plugin.

---

## HTTP

Performs an HTTP request and evaluates the response.

**Plugin type**: `http`

**Target**: A full URL including scheme (e.g. `https://example.com/health`).

### Configuration

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `method` | string | `GET` | HTTP method: `GET`, `POST`, `PUT`, `DELETE`, `PATCH`, `HEAD`, `OPTIONS` |
| `headers` | object | `{}` | Map of request headers (`"Header-Name": "value"`) |
| `body` | string | `""` | Request body (for POST/PUT/PATCH) |
| `follow_redirects` | bool | `true` | Follow HTTP redirects |
| `insecure_skip_verify` | bool | `false` | Skip TLS certificate verification |

### Default Status Logic

| HTTP Status Code | Check Status |
|------------------|-------------|
| 2xx | `up` |
| 5xx | `down` |
| Other (3xx, 4xx) | `degraded` |

If the request fails entirely (connection refused, timeout, DNS failure), the status is `down`.

### Result Details

The following fields are available in the result `details` and for [condition evaluation](conditions.md):

| Field | Type | Description |
|-------|------|-------------|
| `Status` | int | HTTP status code |
| `ResponseTime` | int | Response time in milliseconds |
| `Body` | string | Response body (truncated to 1 MB) |

### Examples

Basic health check:

```json
{
  "plugin_type": "http",
  "target": "https://api.example.com/health",
  "config": {"method": "GET"},
  "conditions": "Status == 200 && ResponseTime < 1000"
}
```

POST with custom headers:

```json
{
  "plugin_type": "http",
  "target": "https://api.example.com/status",
  "config": {
    "method": "POST",
    "headers": {"Authorization": "Bearer token123", "Content-Type": "application/json"},
    "body": "{\"check\": true}"
  },
  "conditions": "Status == 200 && jsonpath(Body, \"healthy\") == true"
}
```

---

## TCP

Tests TCP connectivity with optional banner reading.

**Plugin type**: `tcp`

**Target**: `host:port` (e.g. `db.example.com:5432`).

### Configuration

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `banner_check` | string | `""` | String that must appear in the server banner. If set, the plugin reads the first line after connecting. |
| `send_data` | string | `""` | Data to send to the server immediately after connecting (before reading the banner) |

### Default Status Logic

- Connection successful, no banner check: `up`
- Connection successful, banner matches: `up`
- Connection successful, banner does not match: `down`
- Connection failed: `down`

### Result Details

| Field | Type | Description |
|-------|------|-------------|
| `Connected` | bool | Whether the TCP connection succeeded |
| `ResponseTime` | int | Connection time in milliseconds |
| `Banner` | string | Server banner (only if `banner_check` is set) |

### Examples

Basic port check:

```json
{
  "plugin_type": "tcp",
  "target": "db.example.com:5432",
  "config": {}
}
```

SSH banner check:

```json
{
  "plugin_type": "tcp",
  "target": "server.example.com:22",
  "config": {"banner_check": "OpenSSH"}
}
```

SMTP with send data:

```json
{
  "plugin_type": "tcp",
  "target": "mail.example.com:25",
  "config": {
    "send_data": "EHLO vigil\r\n",
    "banner_check": "220"
  }
}
```

---

## Ping

Sends ICMP echo requests using `fping` and measures packet loss and latency.

**Plugin type**: `ping`

**Target**: Hostname or IP address (e.g. `10.0.0.1` or `server.example.com`).

!!! warning "Dependency"
    The ping plugin requires `fping` to be installed on the system. Install it with `apt install fping` (Debian/Ubuntu) or `yum install fping` (RHEL/CentOS). The Ansible deployment playbooks install it automatically.

### Configuration

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `count` | int | `4` | Number of ping packets to send |
| `interval_ms` | int | `500` | Interval between packets in milliseconds |

### Default Status Logic

| Packet Loss | Check Status |
|-------------|-------------|
| 0% | `up` |
| 1-99% | `degraded` |
| 100% | `down` |

### Result Details

| Field | Type | Description |
|-------|------|-------------|
| `PacketLoss` | float64 | Packet loss percentage (0-100) |
| `Latency` | int | Average round-trip time in milliseconds |
| `ResponseTime` | int | Same as `Latency` |
| `PacketsSent` | int | Number of packets sent |
| `PacketsRecv` | int | Number of packets received |

### Examples

Basic ping:

```json
{
  "plugin_type": "ping",
  "target": "10.0.0.1",
  "config": {"count": 4, "interval_ms": 500}
}
```

Strict latency requirement:

```json
{
  "plugin_type": "ping",
  "target": "gateway.example.com",
  "config": {"count": 10, "interval_ms": 200},
  "conditions": "PacketLoss == 0 && Latency < 50"
}
```

---

## DNS

Performs DNS record lookups and validates the response.

**Plugin type**: `dns`

**Target**: Domain name to query (e.g. `example.com`).

### Configuration

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `record_type` | string | `A` | DNS record type: `A`, `AAAA`, `MX`, `CNAME`, `TXT`, `NS`, `SOA`, `PTR` |
| `resolver` | string | system default | DNS resolver address (e.g. `8.8.8.8` or `1.1.1.1:53`). Uses system resolver from `/etc/resolv.conf` if empty. |
| `expected_value` | string | `""` | If set, the answer must contain this exact value to be considered `up` |

### Default Status Logic

| Condition | Check Status |
|-----------|-------------|
| NOERROR with matching records | `up` |
| NOERROR with expected_value mismatch | `down` |
| NOERROR but no records of requested type | `degraded` |
| NXDOMAIN | `down` |
| Other error codes (SERVFAIL, etc.) | `degraded` |
| Query failure (timeout, network error) | `down` |

### Result Details

| Field | Type | Description |
|-------|------|-------------|
| `ResponseTime` | int | Query time in milliseconds |
| `DNSRCode` | string | DNS response code (`NOERROR`, `NXDOMAIN`, `SERVFAIL`, etc.) |
| `DNSAnswer` | string | First answer record value |

### Examples

Basic A record check:

```json
{
  "plugin_type": "dns",
  "target": "example.com",
  "config": {"record_type": "A"}
}
```

Validate specific IP:

```json
{
  "plugin_type": "dns",
  "target": "app.example.com",
  "config": {
    "record_type": "A",
    "resolver": "8.8.8.8",
    "expected_value": "93.184.216.34"
  }
}
```

MX record check:

```json
{
  "plugin_type": "dns",
  "target": "example.com",
  "config": {"record_type": "MX"},
  "conditions": "DNSRCode == \"NOERROR\" && DNSAnswer != \"\""
}
```

---

## TLS

Connects via TLS and validates the certificate expiration date and chain.

**Plugin type**: `tls`

**Target**: `host:port` or just hostname (defaults to port 443). Examples: `example.com`, `example.com:8443`.

### Configuration

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `warning_days` | int | `30` | Days before expiry to trigger `degraded` status |
| `critical_days` | int | `7` | Days before expiry to trigger `down` status |
| `check_chain` | bool | `true` | Verify the full certificate chain. When `false`, accepts self-signed certificates. |
| `expected_issuer` | string | `""` | Expected certificate issuer Common Name. If set, a mismatch results in `down`. |

### Default Status Logic

| Condition | Check Status |
|-----------|-------------|
| Certificate valid, > warning_days remaining | `up` |
| Certificate valid, <= warning_days remaining | `degraded` |
| Certificate valid, <= critical_days remaining | `down` |
| Certificate expired | `down` |
| Connection failed or no certificate | `down` |
| Issuer mismatch (when expected_issuer is set) | `down` |

### Result Details

| Field | Type | Description |
|-------|------|-------------|
| `Connected` | bool | Whether the TLS connection succeeded |
| `ResponseTime` | int | Connection time in milliseconds |
| `CertificateExpirationHours` | float64 | Hours until certificate expiry |
| `CertificateIssuer` | string | Certificate issuer Common Name |
| `CertificateSubject` | string | Certificate subject Common Name |
| `CertificateNotAfter` | string | Expiry date (RFC 3339 format) |

### Examples

Basic certificate check:

```json
{
  "plugin_type": "tls",
  "target": "example.com",
  "config": {"warning_days": 30, "critical_days": 7}
}
```

Custom port with issuer validation:

```json
{
  "plugin_type": "tls",
  "target": "internal.example.com:8443",
  "config": {
    "warning_days": 14,
    "critical_days": 3,
    "check_chain": true,
    "expected_issuer": "Let's Encrypt Authority X3"
  }
}
```

Accept self-signed certificates (only check expiry):

```json
{
  "plugin_type": "tls",
  "target": "self-signed.local:443",
  "config": {
    "check_chain": false,
    "warning_days": 30,
    "critical_days": 7
  }
}
```

---

## SOCKS5

Validates a SOCKS5 proxy by connecting through it and making an HTTP request to a test URL. Confirms end-to-end proxy functionality including authentication.

**Plugin type**: `socks5`

**Target**: `host:port` of the SOCKS5 proxy (e.g. `154.41.95.130:30052`).

### Configuration

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `username` | string | *required* | SOCKS5 authentication username |
| `password` | string | *required* | SOCKS5 authentication password |
| `test_url` | string | `https://ipv4.icanhazip.com` | Absolute `http`/`https` URL fetched through the proxy to validate connectivity |
| `expected_ip` | string | `""` | Expected public IP. If set, mismatch = `down`. If empty, any success = `up` |
| `timeout_seconds` | int | `15` | Timeout for the proxied HTTP request |
| `insecure_skip_verify` | bool | `false` | Skip TLS verification for the test URL |

### Default Status Logic

| Condition | Check Status |
|-----------|-------------|
| Proxy connects, HTTP 2xx, IP matches expected | `up` |
| Proxy connects, HTTP 2xx, no expected_ip set | `up` |
| Proxy connects, HTTP 2xx, empty body | `degraded` |
| Proxy connects, HTTP 2xx, IP mismatch | `down` |
| Proxy connects, HTTP non-2xx | `down` |
| Connection failed (auth, timeout, refused) | `down` |

### Result Details

| Field | Type | Description |
|-------|------|-------------|
| `Connected` | bool | Whether the proxy accepted the connection |
| `Status` | int | HTTP status code from the test URL |
| `ResponseTime` | int | Total round-trip time in milliseconds (proxy + HTTP) |
| `PublicIP` | string | Public IP address returned by the test URL |

### Examples

Basic proxy check (just verify it works):

```json
{
  "plugin_type": "socks5",
  "target": "154.41.95.130:30052",
  "config": {
    "username": "myuser",
    "password": "mypass"
  }
}
```

With IP validation and latency condition:

```json
{
  "plugin_type": "socks5",
  "target": "154.41.95.130:30052",
  "config": {
    "username": "myuser",
    "password": "mypass",
    "expected_ip": "154.41.95.130"
  },
  "conditions": "Connected == true && ResponseTime < 5000"
}
```

Custom test URL:

```json
{
  "plugin_type": "socks5",
  "target": "217.9.10.130:30052",
  "config": {
    "username": "myuser",
    "password": "mypass",
    "test_url": "https://api.ipify.org",
    "timeout_seconds": 10
  }
}
```

`test_url` is subject to the same private-target restrictions as other active checks unless `allow_private_targets` is enabled.


## Exchange Autodiscover

**Plugin types**: `autodiscover`, `autodiscover4`, `autodiscover6`.

**Target**: the individual Exchange hostname, optionally with a port. A strict
HTTPS URL ending in `/Autodiscover/Autodiscover.xml` is also accepted.

The check sends one authenticated POX XML POST to that endpoint. It validates
HTTP 200, an Autodiscover settings response and an HTTPS Exchange service URL.
HTTP/XML redirects, authentication errors, XML errors and generic HTML pages
are failures. It does not follow returned service URLs or open an OWA session.

| Configuration | Default | Meaning |
|---|---|---|
| `username` | required | Exchange authentication identity |
| `password` | required | Password; encrypted with the configured Vigil encryption key |
| `email` | required | SMTP address whose Autodiscover settings are requested |
| `auth_method` | `basic` | Basic over HTTPS; NTLM is not implemented |
| `timeout_seconds` | 30 | Overall request deadline, maximum 120 seconds |
| `insecure_skip_verify` | false | Keep false to validate the server certificate |

The check's outer timeout should be at least `timeout_seconds`. Results contain
`Stage`, `Status`, `Connected`, `ResponseTime` and `AutodiscoverValid`, without the
response body or credentials. Conditions can use `AutodiscoverValid` and
`ResponseTime`; leaving conditions empty uses the built-in validation.

This exercises the Exchange authentication/configuration path backed by Active
Directory. It does not prove a fresh AD bind on every request (caches may apply),
mailbox access, message delivery or database replication. Keep the DB and peer
checks enabled alongside it.

Deploy the plugin to Vigil **and all assigned sentinels before enabling checks**.
Old sentinels do not recognize these types. Legacy `exchange*` checks perform OWA
login and must be disabled separately when replacing them.
