# Authentication & Roles

Vigil uses OIDC (OpenID Connect) for authentication. Any OIDC-compatible provider works: **Authentik**, Authelia, Keycloak, Azure AD, etc.

This guide focuses on **Authentik** since it's the most common setup.

## Concepts

Vigil has two roles:

| Role | Access |
|------|--------|
| **admin** | Full access: dashboard, hosts, services, checks, settings, sentinels, status page |
| **viewer** | Status page only (`/status`) — read-only view of public services and incidents |

Role assignment is controlled by the `admin_group` setting in the config file:

- If `admin_group` is set, users whose OIDC `groups` claim contains that group get **admin**. Everyone else gets **viewer**.
- If `admin_group` is empty or omitted, **all authenticated users are admins** (backward compatible).

API tokens (Bearer auth) always have the **admin** role.

---

## Setup with Authentik

### 1. Create the application and provider

1. In Authentik, go to **Applications → Providers → Create**
2. Choose **OAuth2/OpenID Provider**
3. Fill in:
    - **Name**: `Vigil`
    - **Authorization flow**: pick your default (e.g. `default-provider-authorization-implicit-consent`)
    - **Client type**: `Confidential`
    - **Redirect URIs**: `https://vigil.example.com/auth/callback`
4. Note the **Client ID** and **Client Secret**
5. Go to **Applications → Create**:
    - **Name**: `Vigil`
    - **Slug**: `vigil`
    - **Provider**: select the one you just created

### 2. Configure scopes

Vigil requests the scopes `openid`, `profile`, and `email`. These are included by default in Authentik.

For role-based access, Vigil needs the `groups` claim in the ID token. In Authentik, this is automatic if you include the **authentik default OAuth Mapping: OpenID 'groups'** scope mapping in your provider (it's included by default).

!!! tip "Verify groups are in the token"
    You can check by decoding the ID token at [jwt.io](https://jwt.io). Look for a `groups` claim containing an array of group names.

### 3. Create the groups

In Authentik, go to **Directory → Groups** and create:

| Group | Purpose |
|-------|---------|
| `vigil-admins` | Full admin access to Vigil |

You can name the group whatever you want — just match it in the Vigil config.

Then add your admin users to that group.

Users who authenticate but are **not** in the admin group will automatically get the **viewer** role (status page only).

### 4. Configure Vigil

```yaml title="config.yaml"
auth:
  dev_mode: false
  oidc:
    issuer_url: "https://authentik.example.com/application/o/vigil/"
    client_id: "your-client-id"
    client_secret: "your-client-secret"
    redirect_url: "https://vigil.example.com/auth/callback"
    cookie_secret: ""  # Generate with: openssl rand -hex 32
    admin_group: "vigil-admins"
```

Generate the `cookie_secret`:

```bash
openssl rand -hex 32
```

!!! warning "issuer_url format"
    The `issuer_url` must match Authentik's OIDC discovery endpoint exactly. For Authentik, the format is:
    ```
    https://<authentik-domain>/application/o/<app-slug>/
    ```
    The trailing slash is required.

### 5. Restart Vigil

```bash
sudo systemctl restart vigil
```

Visit `https://vigil.example.com/` — you should be redirected to Authentik's login page.

---

## How it works

```
Browser → GET / → Vigil middleware → no session cookie → redirect to /auth/login
  → Click "Sign in" → redirect to Authentik
  → User authenticates at Authentik
  → Authentik redirects to /auth/callback with code
  → Vigil exchanges code for ID token
  → Extracts: preferred_username, email, groups
  → Encrypts session data into vigil_session cookie (8h TTL)
  → Redirects to /
```

On every request, the middleware:

1. Checks for `Authorization: Bearer <token>` header → API token lookup (always admin)
2. Falls back to `vigil_session` cookie → decrypt → check groups for role

### Role resolution

```
if admin_group is not configured:
    role = admin              # backward compatible
else if user's groups contain admin_group:
    role = admin
else:
    role = viewer
```

### What viewers can access

| Route | Viewer | Admin |
|-------|--------|-------|
| `GET /status` | Yes | Yes |
| `GET /` (dashboard) | Redirects to `/status` | Yes |
| `GET /hosts`, `/services`, etc. | 403 / redirect | Yes |
| `GET /settings` | 403 / redirect | Yes |
| `GET /api/v1/*` | 403 JSON | Yes |
| `POST/PUT/DELETE /api/v1/*` | 403 JSON | Yes |

---

## Setup with other providers

### Authelia

```yaml
auth:
  oidc:
    issuer_url: "https://authelia.example.com"
    client_id: "vigil"
    client_secret: "your-secret"
    redirect_url: "https://vigil.example.com/auth/callback"
    cookie_secret: "64-hex-chars"
    admin_group: "vigil-admins"
```

Make sure Authelia includes the `groups` claim in the ID token.

### Keycloak

```yaml
auth:
  oidc:
    issuer_url: "https://keycloak.example.com/realms/your-realm"
    client_id: "vigil"
    client_secret: "your-secret"
    redirect_url: "https://vigil.example.com/auth/callback"
    cookie_secret: "64-hex-chars"
    admin_group: "vigil-admins"
```

In Keycloak, add a **Group Membership** mapper to your client to include groups in the ID token as the `groups` claim.

---

## Troubleshooting

### "Authentication failed" after callback

- Check that `issuer_url` matches Authentik's discovery URL exactly
- Verify `client_secret` is correct
- Check Vigil logs for `auth: token exchange failed` or `auth: ID token verification failed`

### Users always get viewer role

- Verify the group name in `admin_group` matches exactly (case-sensitive)
- Check that the user is actually in the group in Authentik
- Decode the ID token and verify the `groups` claim contains the expected group name

### "Invalid state" error

- Check that `redirect_url` matches exactly what's configured in both Vigil and Authentik
- Ensure cookies are not being blocked (SameSite=Lax is used)

### Session expires after 8 hours

This is by design. The session cookie has a `MaxAge` of 8 hours. Users need to re-authenticate after that.

### Dev mode

For local development, you can bypass authentication entirely:

```yaml
auth:
  dev_mode: true
```

All requests will use the username `dev` with the `admin` role. Never use this in production.
