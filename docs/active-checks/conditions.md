# Condition Expressions

## Overview

Each active check can define an optional `conditions` string — a boolean expression evaluated after the plugin executes. When the expression evaluates to `false`, the check status is forced to `down` regardless of what the plugin determined.

Conditions use the [expr-lang/expr](https://github.com/expr-lang/expr) expression language and must evaluate to a boolean.

## Variables

The following variables are available in condition expressions. Their values come from the plugin's result `details`:

| Variable | Type | Source Plugins | Description |
|----------|------|---------------|-------------|
| `Status` | int | HTTP | HTTP response status code |
| `ResponseTime` | int | All | Round-trip time in milliseconds |
| `Body` | string | HTTP | HTTP response body |
| `Connected` | bool | TCP, TLS | Whether the connection succeeded |
| `AutodiscoverValid` | bool | Autodiscover | Authenticated XML settings response passed validation |
| `CertificateExpirationHours` | float64 | TLS | Hours until certificate expires |
| `CertificateIssuer` | string | TLS | Certificate issuer Common Name |
| `PacketLoss` | float64 | Ping | Packet loss percentage (0-100) |
| `Latency` | int | Ping | Average RTT in milliseconds |
| `DNSRCode` | string | DNS | DNS response code (e.g. `NOERROR`, `NXDOMAIN`) |
| `DNSAnswer` | string | DNS | First DNS answer value |

!!! note
    Variables from plugins other than the one running will have their zero value (0, `""`, `false`).

## Functions

### `jsonpath(body, path)`

Extracts a value from a JSON string using [GJSON](https://github.com/tidwall/gjson) syntax.

**Parameters**:

- `body` (string) — the JSON string to search (typically `Body`)
- `path` (string) — a GJSON path expression

**Returns**: the extracted value (string, number, bool, or null). Returns an error if the path is not found.

**Example**:

```
jsonpath(Body, "status") == "ok"
jsonpath(Body, "data.count") > 0
jsonpath(Body, "services.#(name==\"web\").healthy") == true
```

## Expression Syntax

Conditions use standard comparison and logical operators:

| Operator | Description |
|----------|-------------|
| `==`, `!=` | Equality |
| `<`, `>`, `<=`, `>=` | Comparison |
| `&&` | Logical AND |
| `\|\|` | Logical OR |
| `!` | Logical NOT |
| `in` | Membership (`"x" in ["x","y"]`) |
| `matches` | Regex match (`Body matches "ok"`) |
| `contains` | String containment (`Body contains "success"`) |

Parentheses `()` can be used for grouping. String literals use double quotes.

For full expression syntax, see the [expr documentation](https://expr-lang.org/docs/language-definition).

## Validation

Condition expressions are validated at creation time (`POST /api/v1/active-checks`) and update time (`PUT /api/v1/active-checks/{id}`). The API returns a `400 Bad Request` with a descriptive error if the expression has a syntax error or references unknown variables.

## Evaluation Behavior

- If `conditions` is **empty**, the check always uses the plugin's default status.
- If `conditions` evaluates to **true**, the plugin's status is kept as-is.
- If `conditions` evaluates to **false**, the status is forced to **`down`**.
- If evaluation **fails** (runtime error), the status is forced to **`down`** and a warning is logged.

The `conditions_met` field in `active_check_results` records the boolean outcome.

## Examples

### HTTP status and response time

```
Status == 200 && ResponseTime < 500
```

Passes when the HTTP response is 200 and completes in under 500ms.

### JSON body validation

```
Status == 200 && jsonpath(Body, "status") == "ok"
```

Passes when the response is 200 and the JSON body contains `{"status": "ok"}`.

### Nested JSON extraction

```
jsonpath(Body, "data.database.connected") == true && jsonpath(Body, "data.queue.length") < 1000
```

### TLS certificate expiry

```
CertificateExpirationHours > 720
```

Passes when the certificate has more than 30 days (720 hours) until expiry.

### Ping quality

```
PacketLoss == 0 && Latency < 100
```

Passes with zero packet loss and sub-100ms latency.

### DNS validation

```
DNSRCode == "NOERROR" && DNSAnswer == "93.184.216.34"
```

Passes when DNS resolves without error and returns the expected IP address.

### Combined HTTP check

```
Status >= 200 && Status < 300 && ResponseTime < 2000 && Body contains "healthy"
```

Passes for any 2xx status under 2 seconds with "healthy" in the response body.
