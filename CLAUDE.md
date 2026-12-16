# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

Tyche is a personal finance web app: Go (stdlib `net/http`, Go 1.27) + HTMX/Alpine.js + Tailwind 4, Templ templates, SQLite (one DB per user) via sqlc, Goose migrations, OAuth2 + JWT auth, Air for live reload.

## Setup

```bash
cp .env.example .env
mkdir data logs
git submodule update --init --depth 1   # simple-icons (brand icons)
npm install                             # Tailwind
```

The sqlite3 driver is built with SQLCipher (`mattn/go-sqlite3` replaced by `jgiannuzzi/go-sqlite3`, sqlcipher branch): it needs the `sqlcipher` build tag and OpenSSL's libcrypto (headers + `pkg-config`). The Makefile sets them, so **always build and test through it** (`make test`, `make build`); a plain `go test` panics in `internal/sqlite`. Import `internal/sqlite` instead of the driver.

## Commands

```bash
make dev            # app (Air) + templ watch + css watch
make build          # dev build
make release        # static binary (needs libcrypto.a)
make sqlgen         # sqlc: sql/query/*.sql → internal/queries, sql/shared/query → internal/sharedqueries
make templ          # .templ → *_templ.go
make css            # Tailwind
make migrate-create # new migration
make regen-db       # WARNING: deletes all data
```

The `templ` CLI is a Go tool (`go tool templ`, `tool` directive in `go.mod`). Never use a globally installed `templ` (version mismatch → `undefined: templ.ResolveAttributeValue`). Upgrade with `go get -tool github.com/a-h/templ/cmd/templ@<ver>`.

### Running tests: only what the change touches
The full suite is slow; never run `make test` (all packages) by default.
```bash
make test PKG=./internal/models                       # one package
make test PKG='./internal/models ./internal/handler'  # several
make test PKG=./internal/handler RUN='TestQuickAdd|TestBulkEdit'  # matching tests only
```
- Changed `internal/X` → test `./internal/X`; add a direct caller's package only when the change alters its behavior.
- `internal/handler` is the slowest: always pass `RUN` with the tests for the feature touched (`grep -l` its `_test.go` files).
- Template-only (`.templ`), CSS or JS changes: `make templ` + `make build` is enough unless a test asserts on that markup.
- SQL query changes: `make sqlgen`, then that resource's repository tests (`RUN`).
- Whole suite only when asked, or for cross-cutting changes (migrations, widely used `models` types, middleware, `internal/sqlite`).

### Deployment
Pushing to `main` deploys to AWS (`.github/workflows/deploy.yml` → ECR → ECS service `tyche-service` on the shared **pantheon** host, a `t4g.small` (2 GB) also running Takt: watch memory use on `pantheon.omareloui.com`). The host, the data volume, Caddy and the snapshots live in the `omareloui/pantheon` repo; this repo owns only the app task (`aws/infra/`). Changes to `aws/infra/task-definition.json` need `aws/infra/up.sh <image>`. See `aws/README.md`.

## Architecture

- **Per-user DB**: `data/{provider_prefix}_{oauth_id}.sqlite`, managed by `TenantManager` (`internal/repository/repository.go`): lazy creation, auto migrations, seeding (`internal/seeder/`), idle cleanup. A tenant DB has a **single connection**: avoid parallel queries per request. Optionally encrypted (SQLCipher, keys in `internal/vault`).
- **Shared DB** (`data/shared.sqlite`, migrations in `sql/shared/schema`, queries in `sql/shared/query`): data common to all users (fx rates, shared SMS templates, vaults, AI usage, caches).
- **Request flow**: router (`internal/router`) → middleware (`CorrelationID`, `RequestLogger`, `Auth`, `Vault`, …, `Protected` via `handle()`) → handler (`internal/handler`, one file per resource) → repository (`internal/repository`, resolves the tenant DB from JWT claims in ctx via `dbFromCtx`) → templ views (`web/views`).
- Generated code: `internal/queries/`, `internal/sharedqueries/`, `web/views/**/*_templ.go`, `web/public/styles/main.css`. Gitignored; never commit or hand-edit.

## Rules and conventions

**Handlers** are methods on `*Handler` returning a templ component (`route_handler` renders it); most return HTMX partials, not full pages. JSON endpoints use `HandlerJSONMethod` via `handlePubJSON()`. Repository methods take `ctx` and resolve the tenant DB themselves.

**Errors**: return `resperr.New(code, msg)`; anything else is a 500 whose message is only logged. JSON routes answer `{"error": msg}`. HTMX toasts go through an `HX-Trigger` `toast` `{lines, level}` (never an `error` key: htmx treats it as an error event).

**Validation**: models implement `SanitizeAndValidate(sani, valid)` (sanitize, then go-playground/validator struct tags, typed errors). IDs are ULIDs (`internal/idgen`).

**Logging**: log IDs, counts, kinds/statuses and errors only; never an entity (`zap.Any(model)`), an amount, a name, free text, an email, a time zone or query string values. A tenant is `zap.String("tenant_id", …)`, never the raw oauth id. `internal/logger/privacy_test.go` enforces it.

**Markdown / user HTML**: user text reaches a page as HTML only through `markdown.HTML` (sanitized). Never `templ.Raw` user text.

**Analysis rule**: every spending/income/category/merchant analysis uses `Transaction.AnalysisAmount()`, never raw `amount`. In SQL: net expenses of their reimbursements and sub transactions (`t.amount - (SELECT TOTAL(rt.amount) FROM transactions AS rt WHERE rt.reimburses_id = t.id) - (SELECT TOTAL(st.amount) FROM transactions AS st WHERE st.parent_id = t.id)`), skip `reimburses_id IS NOT NULL`, `transfer_pair_id IS NOT NULL`, and for-others rows fully paid back (see `GetMerchantSpending`). Adjustments and item lines are out of every analysis. Queries about money moved (balances, history, card activity, holdings, duplicates, matching) skip `parent_id IS NOT NULL`.

**Months**: budgets, dashboard, analytics and goal plans use the user's months (`models.MonthStart`, `internal/models/period.go`, start day from `user.start_of_period` riding in the claims). SQL takes a `From`/`To` range, never `STRFTIME('%Y-%m')`. Card cycles, gam'yaas and recurrent txs stay calendar-based.

**Dates and times**:
- Date-only values parse to midnight UTC. Compare a picked day with `Handler.userToday` (today in `user.timezone`), never `time.Now()`.
- Stored times keep their zone. Templates show times of day through `tzctx.In(ctx, t)`, never `t.Format` directly.

**Money**: format amounts with `Currency.Format` (handles metals' oz/g), never `formatters.FormatAmount` with a symbol. Metals are stored in troy ounces. Fiat amounts rounded with `Currency.Round`. Exchange rates via `internal/fxrate` (tests set them with `fxrate.SetRates`).

**Migrations**:
- Dropping a column with a foreign key needs a table rebuild; with foreign keys on, `DROP TABLE` fires ON DELETE actions (rebuilding `transactions` would cascade-delete sub transactions). Such a migration is `-- +goose NO TRANSACTION` with `PRAGMA foreign_keys = OFF` around its own `BEGIN`/`COMMIT` (see `20261103000000_goal_accounts.sql`).
- Tenant migrations run through a goose Provider (`internal/repository/migrations.go`): SQL files of `sql/schema` plus `tenantGoMigrations` (one-off Go backfills, each registering itself from its own file). Removing one = deleting its file; the app must tolerate the unbackfilled state.
- Foreign keys are enforced (`PRAGMA foreign_keys = ON`).

**Queries**: write SQL in `sql/query/*.sql` with sqlc annotations, then `make sqlgen`. List filters use one query with nullable filters (`sqlc.narg(x) IS NULL OR ...`, `LIMIT -1` = all). Keep `GetTransactionsSummary`'s WHERE in sync with `GetTransactions`.

**UI**:
- Reuse the app's components; never hand-roll UI one exists for (switches `form.Toggle`, dropdowns `form.Combobox`, times `form.TimeSelect`, drawers `components.Drawer` / `form.DrawerForm`, searches `components.ExpandingSearch`, cards `components.GlassCard`, icons `web/views/icons`, …). Look in `web/views/components/`, `web/views/form/` and the views first. If one can't do it, extend it with a parameter/variant keeping existing calls unchanged.
- Never a native `<select>` or `<input type="time">`: `form.Combobox` (value in a hidden input firing `change`, so `hx-trigger="change"` goes in `InputAttrs`) and `form.TimeSelect`.
- Add/edit forms open in drawers: create forms are `form.SheetForm` (handler calls `drawerCreated(w)` on success), edit forms are fetched into `#drawer` (`drawerSaved(w, "#<card id>", swap)` on success; `internal/handler/drawer.go`).
- After a change, re-render only the affected entities (rows, cards, summaries that sum them), never the whole page or list: re-rendering a list loses its search, filters, sort, scroll and Alpine state. Answer the change and swap the rest out of band:
  - OOB views: `hx-swap-oob` components keyed by the entity's id, an `oob bool` param on the row/card templ (e.g. `AccountOOB`/`AccountReplaceOOB`/`AccountDeleteOOB`, `CounterpartyReplaceOOB`, `GoalOOB`, `RecurrentTxOOB`, `CategoryOOB`, `BalanceOOB`, `*SummaryOOB`, `ItemsChangedOOB`), joined to the answer with `joinComponents` or written with `renderToBody`.
  - Bulk actions: `bulkAnswer(w, ev, oob)` / `bulkDeleted(..., oob)` (`internal/handler/bulk.go`), e.g. `accountsOOB`.
  - Drawers: `drawerSaved(w, "#<card id>", swap)` retargets the saved card; drawers keyed with `data-patch` (`components.Drawer`, transaction details) are diffed by `web/public/js/patch.js`, only changed elements replaced.
  - Only when on the page holding them: check `HX-Current-URL` (its path, and its query for the page's range/filters; see `itemsOOB`, `loadedTxListData`).
  - A whole-list refresh event (`ItemsChangedEvent`, …) is for changes adding or removing many rows (merge, split, import).
- List pages use the shared list engine (`web/public/js/list-nav.js`, `components.ListPageAttrs`); don't add a page's own `@keydown.slash.window`. New transactions page shortcuts go in `txShortcutGroups`.
- Charts are server-rendered HTML/SVG (no chart JS); on touch, use `chartScrub`.
- Never name a Go file `*_windows.go` (GOOS build constraint).

**PWA**: bump `sw.js`'s `CACHE` when changing `PRECACHE`. The service worker never caches pages or partials.

**Admin routes**: `/admin/*` use `handle(h.X, middleware.Admin)` (tenant ID in `ADMIN_TENANT_IDS`, else 404).

**AI features** (Gemini, `internal/gemini`): each call is recorded in the shared DB's `receipt_scans` with its `kind` (`models.ScanKinds`) and counted against a per-tenant monthly limit. Send the model refs (`A<i>`, `C<i>`, …), never IDs; never log prompts, questions or answers. Guessers are faked in tests.

## Important Notes

- Never commit `.env` files or `data/*.sqlite` databases.
- Authentication is OAuth-only.
