# KieAPI WhatsApp on a standalone LibreDesk server

LibreDesk can manage many WhatsApp numbers through the KieAPI Social Messaging API (`/v1/social`). Each KieAPI WhatsApp channel maps to one LibreDesk inbox, so conversations stay isolated by contact + inbox and keep the existing assignment, RBAC, tags, macros, notes, and search behaviour.

Existing Meta Cloud API WhatsApp inboxes are unchanged. KieAPI inboxes use the channel `kieapi_whatsapp` and do not apply Meta's 24-hour customer service window.

## Docker Compose

1. Start LibreDesk with the repository `docker-compose.yml` as described in the README.
2. Put the app behind HTTPS. KieAPI only accepts a public HTTPS webhook URL.
3. After the first install or upgrade, run the database upgrade if the container command does not already do so:

```shell
docker exec -it libredesk_app ./libredesk --upgrade --yes --config /libredesk/config.toml
```

4. Sign in as an administrator and open **Admin → WhatsApp Accounts**. Connect numbers from this page. New Inbox only offers Email and Live chat.

## Configure KieAPI

1. Set **API Base URL** (default `https://kieapi.com`).
2. Paste the Team API Key. LibreDesk stores it encrypted and never returns the plaintext value.
3. Save the settings.
4. Copy the displayed webhook URL (`https://your-host/webhooks/kieapi`) and click **Register webhook on KieAPI**. LibreDesk stores the signing secret returned by `PUT /v1/social/webhook`.
5. Connect a number:
   - **QR code**: scan `login.qr` from WhatsApp → Linked devices.
   - **Phone pairing code**: enter the international number, then type the returned `login.code` on the phone.
   - Each number needs its own proxy (`socks5` or `http`, host, port, optional username and password).
6. When the channel status becomes `connected`, LibreDesk creates or links the matching inbox automatically.
7. Use **Sync from KieAPI** to import channels that were already connected on the Team account.

Agents reply from the shared inbox with normal text and media. There is no template-only composer lock.

## Behaviour notes

- Inbound webhooks are verified with `X-Spider-Signature: sha256=<HMAC-SHA256 of the raw body>`.
- Retried deliveries are ignored by `X-Spider-Event-Id` and by the WhatsApp message ID.
- Attachments are downloaded with `GET /v1/social/attachments/{attachment_id}` and stored as LibreDesk media.
- 1:1 chats become contacts keyed by phone digits. Group messages are ingested into a conversation keyed by the group ID (`grp_…`); replies go back to that group.
- Phone numbers are masked in the account list. Proxy passwords, API keys, and webhook secrets are never shown again after save.
- Only `qr` and `phone` pairing are supported.

## Required KieAPI permissions

The Team API key needs `social:read`, `social:manage`, and `social:send`.
