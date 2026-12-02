# Signing in with Microsoft Entra ID

Greenlight supports single sign-on with Microsoft Entra ID (formerly Azure AD) using OpenID Connect. Once it is configured, **people can only sign in with Microsoft**: there are no Greenlight passwords. Anyone in your tenant can click **Sign in with Microsoft**. Their Greenlight account is created on first sign-in, and Entra app roles or groups can decide their Greenlight role.

The same settings work for any OpenID Connect provider (Okta, Google Workspace, Keycloak, …): use `GREENLIGHT_OIDC_ISSUER` instead of the tenant id.

> Menu names below match the Microsoft Entra admin center at the time of writing. Microsoft renames things occasionally, so look for the closest equivalent if a label differs.

## 1. Register Greenlight in Entra ID

1. In the [Microsoft Entra admin center](https://entra.microsoft.com), go to **Applications → App registrations → New registration**.
2. **Name:** `Greenlight`. **Supported account types:** *Accounts in this organizational directory only* (single tenant).
3. **Redirect URI:** platform **Web**, value `https://<your-greenlight-address>/api/v1/auth/oidc/callback`, for example `https://greenlight.example.com/api/v1/auth/oidc/callback`.
4. Click **Register**. On the **Overview** page, copy the **Application (client) ID** and the **Directory (tenant) ID**.
5. Go to **Certificates & secrets → Client secrets → New client secret**. Copy the secret's **Value** now; it is only shown once. Note its expiry date: Greenlight sign-in stops working when it expires, so put a reminder in your calendar to rotate it.
6. Optional: **Token configuration → Add optional claim → ID → email**. Without it Greenlight uses the user principal name (`preferred_username`), which is usually the same as the email address.

## 2. Choose how roles are assigned (optional)

Everyone who signs in gets `GREENLIGHT_OIDC_DEFAULT_ROLE` (default **tester**) unless a mapping says otherwise. To give leads and admins their role automatically, use **one** of these:

**A. App roles (recommended).**
1. In the app registration, go to **App roles → Create app role**. For example: display name `Greenlight Lead`, allowed member types *Users/Groups*, value `Greenlight.Lead`. Create `Greenlight.Admin` and `Greenlight.Viewer` the same way if you need them.
2. Under **Enterprise applications → Greenlight → Users and groups → Add user/group**, assign people or groups to those roles.
3. Set `GREENLIGHT_OIDC_GROUP_ROLES=Greenlight.Lead=lead,Greenlight.Admin=admin,Greenlight.Viewer=viewer`.

**B. Security groups.**
1. In the app registration, go to **Token configuration → Add groups claim**, choose *Security groups*, and for the **ID** token choose *Group ID*.
2. Map group **object IDs** (from each group's overview page), for example `GREENLIGHT_OIDC_GROUP_ROLES=3f2a…-…=lead,9c1b…-…=admin`.

People in more than about 200 groups get no groups in their token (Entra's "groups overage"). Greenlight logs a warning and they get the default role. App roles don't have this limit.

How roles are applied at each sign-in:
- If a mapping matches, the highest matching role is used.
- If a person leaves the group or app role that gave them their role, they go back to the default role at their next sign-in.
- A role an admin sets by hand on the **Users** page is kept unless a mapping matches.
- An admin is never demoted by a mapping unless some mapping grants admin. That way the built-in admin cannot be locked out by mistake.

## 3. Restrict who can sign in (optional)

By default any account in your tenant can sign in, and gets the default role. To limit access to specific people or groups, open **Enterprise applications → Greenlight → Properties** and set **Assignment required?** to **Yes**, then assign users or groups under **Users and groups**.

To stop Greenlight creating accounts automatically, set `GREENLIGHT_OIDC_AUTO_CREATE=false`. Only people an admin has added under **Users** (no password needed) can then sign in.

## 4. Configure Greenlight

```bash
GREENLIGHT_PUBLIC_URL=https://greenlight.example.com      # exactly how people reach Greenlight
GREENLIGHT_ADMIN_EMAIL=jo.smith@yourcompany.com           # your first admin's Microsoft sign-in email
GREENLIGHT_ENTRA_TENANT_ID=<Directory (tenant) ID>
GREENLIGHT_OIDC_CLIENT_ID=<Application (client) ID>
GREENLIGHT_OIDC_CLIENT_SECRET=<client secret value>
# optional
GREENLIGHT_OIDC_GROUP_ROLES=Greenlight.Lead=lead,Greenlight.Admin=admin
GREENLIGHT_OIDC_DEFAULT_ROLE=tester          # viewer | tester | lead | admin
GREENLIGHT_OIDC_AUTO_CREATE=true
GREENLIGHT_PASSWORD_LOGIN=off                # off (default) | admins | all
GREENLIGHT_OIDC_BUTTON_LABEL=Sign in with Microsoft
```

Restart Greenlight. The sign-in page now shows only **Sign in with Microsoft**. If any setting is wrong or missing, Greenlight refuses to start and says which one.

### The first administrator

With single sign-on only, nobody has a password, so the first admin gets in through Microsoft:

- **New install:** Greenlight creates the admin account from `GREENLIGHT_ADMIN_EMAIL`, with no password. The first time that person signs in with Microsoft, the account is linked to them and they are an admin. Use the email their Microsoft sign-in uses (usually their user principal name). Greenlight won't start in single-sign-on-only mode without this setting.
- **Existing install:** an existing admin signs in with Microsoft using the same email as their Greenlight account. They are linked and keep admin.

After that, admins can promote others on the **Users** page, or you can use an app role mapped to `admin`.

### Password sign-in

| `GREENLIGHT_PASSWORD_LOGIN` | Effect |
|---|---|
| `off` (default with SSO) | **Single sign-on only.** No password sign-in, and passwords cannot be set or changed. Passwords stored before the switch stay in the database but can't be used. |
| `admins` | Emergency fallback: only admins can use a password, from an **Administrator sign-in** link. Use this if you want a way in when Entra ID is down or misconfigured. |
| `all` | Everyone can use either method. |

API tokens for CI keep working in every mode. They are for automation, not for people signing in, and each one acts as the user who created it. Revoke a person's tokens (or deactivate them) when they leave.

## How accounts are matched

1. Greenlight remembers each person's Entra identity (issuer + subject) after their first sign-in and uses it from then on, so later email changes don't matter.
2. On someone's first sign-in, an existing Greenlight account with the same email is linked to them, keeping its projects and history. After that, a different identity claiming the same email is refused.
3. Otherwise a new account is created (unless auto-create is off).
4. Deactivated accounts cannot sign in.

Linking by email on first sign-in trusts that the email in your tenant belongs to that person. In a single-tenant setup your directory controls those addresses. Be careful with **guest** accounts, whose email claim is not verified by your organisation: deactivate or link existing Greenlight accounts before inviting guests whose addresses match them.

## Security details

- Authorization-code flow with PKCE (S256), plus `state` and `nonce` checks. The state lives in a signed, HTTP-only, 10-minute cookie.
- The ID token's signature (against the provider's published keys), issuer, audience and expiry are all verified.
- The Greenlight session token is passed back in the URL fragment, which browsers never send to servers, and is removed from the address bar right away.
- The `next` page after sign-in can only be a path inside Greenlight, so the flow can't be used to redirect people to other sites.

## Trying it without a tenant

`backend/cmd/mock-oidc` is a fake identity provider for local development only: it signs anyone in. Run it and point Greenlight at it:

```bash
cd backend && go run ./cmd/mock-oidc
```

```bash
GREENLIGHT_OIDC_ISSUER=http://localhost:9000 GREENLIGHT_OIDC_CLIENT_ID=greenlight GREENLIGHT_OIDC_CLIENT_SECRET=dev-secret \
GREENLIGHT_PUBLIC_URL=http://localhost:8080 GREENLIGHT_OIDC_GROUP_ROLES=qa-leads=lead go run ./cmd/greenlight
```

## Troubleshooting

| Symptom | Likely cause |
|---|---|
| Microsoft says the reply URL does not match (AADSTS50011) | The redirect URI in the app registration must be exactly `GREENLIGHT_PUBLIC_URL` + `/api/v1/auth/oidc/callback`. |
| Greenlight won't start: "set GREENLIGHT_ADMIN_EMAIL" | In single-sign-on-only mode the first admin must be a real Microsoft account; see *The first administrator*. |
| Nobody can get in as admin | Sign in with Microsoft as the person whose email is in `GREENLIGHT_ADMIN_EMAIL`, or temporarily set `GREENLIGHT_PASSWORD_LOGIN=admins`. |
| "Single sign-on is unavailable right now" | Greenlight cannot reach `login.microsoftonline.com`. Check outbound HTTPS from the server. |
| "Sign-in failed while talking to the identity provider" | Usually a wrong or expired client secret. The server log has the details. |
| "The identity provider's response could not be verified" | Wrong client id or tenant id, or the server clock is off. |
| Everyone gets the default role | The role values or group IDs in `GREENLIGHT_OIDC_GROUP_ROLES` don't match the token, or the groups claim isn't configured. |
