# API Tokens

API tokens allow CLI tools, scripts, and sentinel agents to authenticate with the Vigil API without going through the OIDC login flow.

## Token format

Tokens follow the format `vigil_` followed by 64 hex characters (32 random bytes):

```
vigil_a1b2c3d4e5f6...
```

Tokens are stored as SHA-256 hashes in the database — the plaintext token is only shown once at creation time.

## Creating a token

### Via the Web UI

1. Go to **Tokens** in the navigation
2. Click **+ Create Token**
3. Enter a descriptive name (e.g. "CI/CD pipeline", "monitoring script")
4. Optionally set an expiration date
5. Click **Create**
6. **Copy the token immediately** — it won't be shown again

### Via the API

```bash
curl -X POST https://vigil.example.com/api/v1/tokens \
  -H "Content-Type: application/json" \
  -d '{"name": "my-script", "expires_at": "2027-01-01T00:00:00Z"}'
```

The `expires_at` field is optional. If omitted, the token never expires.

## Using a token

Include the token in the `Authorization` header:

```bash
curl -H "Authorization: Bearer vigil_a1b2c3d4..." \
  https://vigil.example.com/api/v1/hosts
```

API tokens are checked before OIDC cookies, so they work from any client (curl, scripts, sentinel agents, etc.).

## Token lifecycle

| Action | Description |
|--------|-------------|
| **Create** | Generate a new token with an optional expiry date |
| **List** | View all your tokens (name, creation date, last used, expiry) |
| **Revoke** | Delete a token — it becomes immediately unusable |

Tokens are scoped to the user who created them. You can only see and manage your own tokens.

## Sentinel tokens

When you create a sentinel in the UI, a dedicated API token is automatically created with the name `sentinel:<sentinel-name>`. This token is used by the sentinel binary to authenticate with the Vigil API.

## Security best practices

- Give tokens descriptive names so you know what they're for
- Set expiration dates for temporary access
- Revoke tokens you no longer need
- Use a unique token per integration (don't share tokens across scripts)
- Store tokens securely — they provide full API access as your user
