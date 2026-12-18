# Task 480 — GitHub token refresh

Issue [#89](https://github.com/indrasvat/gh-hound/issues/89).

## Spike (2026-12-18)

The installed `gh` 2.108.0 completed `gh auth login --web` against an isolated ghmock OAuth endpoint and stored the expiring credential from that fixture. The initial token lived 60 seconds according to `gh`'s expiry output. `gh auth token --no-refresh` returned the original token and made zero network calls. `gh auth token` returned the replacement after one successful OAuth exchange. The replacement expiry was eight hours after the exchange, matching the fixture's 28,800-second lifetime. Live GitHub token issuance was outside the spike.

Hound lets `gh auth token` handle expiration and refresh persistence. The [2.108.0 token command](https://github.com/cli/cli/blob/v2.108.0/pkg/cmd/auth/token/token.go) warns that interrupting it during rotation can strand the credential, so hound removed its two-second subprocess timeout and performs the initial lookup in the TUI's asynchronous startup.

## Behavior

- [x] After a GitHub 401 with a `gh` token, read the credential again and retry the authenticated request once. Concurrent requests can use a replacement installed by an earlier request.
- [x] Keep the second 401 as an auth error. Keep the original 401 if the lookup fails or returns the same token. Environment tokens keep their existing precedence and do not shell out to `gh`.
- [x] Let a waiting request cancel without interrupting a credential rotation in progress.
- [x] Refuse a missing token before any API call. Structured runs exit 2 with the login message. The TUI shows that message on the existing launch-error screen, including on first launch.
