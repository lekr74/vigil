# Notifications

Vigil sends alert notifications when active checks fail or recover. Notifications are powered by [Shoutrrr](https://containrrr.dev/shoutrrr/) and support multiple services out of the box.

## How it works

```
Active Check fails → Notifier tracks consecutive failures
                   → Threshold reached → Send ALERT to host channels
                   → Check recovers    → Send RECOVERY to host channels
```

1. **Channels** — Named notification endpoints (Telegram, Discord, Slack, Email, Teams, or any webhook). Created in **Settings > Notification Channels**.
2. **Host assignment** — Each host can have one or more channels assigned. All active checks on that host inherit its channels.
3. **Thresholds** — Per-check configurable: how many consecutive failures before alerting, and how many consecutive successes before declaring recovery.

## Notification channels

### Supported types

| Type | Service | What you need |
|------|---------|---------------|
| `telegram` | Telegram | Bot token (from @BotFather) + Chat ID |
| `discord` | Discord | Webhook URL (Server Settings > Integrations > Webhooks) |
| `slack` | Slack | Incoming Webhook URL |
| `email` | Email (SMTP) | SMTP server, port, credentials, from/to addresses |
| `teams` | Microsoft Teams | Incoming Webhook connector URL |
| `generic` | Any webhook | Full HTTPS URL — Vigil sends a POST with the message |

### Creating a channel

1. Go to **Settings** in the navigation
2. Click **+ Add Channel**
3. Enter a name and select the type
4. Fill in the guided form fields (each type has specific fields with help text)
5. Click **Create**

The Web UI builds the Shoutrrr URL automatically from the guided fields — you don't need to know the URL format.

### Testing a channel

Click the refresh icon (&#x21bb;) next to any channel in the list. Vigil sends a test message and reports success or failure.

### Assigning channels to a host

1. Go to the host detail page
2. Open the **Settings** tab
3. Under **Notification Channels**, check the channels you want
4. Click **Save Channels**

All active checks on that host will use these channels for alerts.

## Alert behavior

### Thresholds

Each active check has two threshold settings:

| Setting | Default | Description |
|---------|---------|-------------|
| `notify_down_threshold` | 3 | Number of consecutive failures before sending a DOWN alert |
| `notify_up_threshold` | 2 | Number of consecutive successes before sending a RECOVERY alert |

### State tracking

The notifier maintains per-check, per-source state:

- **Consecutive down counter** — increments on each `down` or `degraded` result, resets on `up`
- **Consecutive up counter** — increments on each `up` result, resets on `down`/`degraded`
- **Notified flag** — prevents duplicate alerts

### First result

The first result after Vigil starts is never alerted. If the check is already down at startup, the state is initialized as "notified" so you'll receive the recovery alert but not a redundant down alert.

### Message format

**Down alert:**

```
🔴 ALERT: hostname — http check on https://example.com is DOWN
Source: server
Message: HTTP 503 Service Unavailable
```

**Recovery alert:**

```
🟢 RECOVERY: hostname — http check on https://example.com is back UP
Source: sentinel #2
Latency: 145ms
```

## Security

- Channel URLs (containing tokens, passwords) are **encrypted at rest** using AES-256-GCM when `encryption_key` is configured
- URLs are **never exposed** to the frontend — the API always returns `***`
- The encryption key is set in the config file under `encryption_key` (32-byte hex string)

## API

See the [REST API Reference](../api/rest.md#notification-channels) for the full channel API.
