# AGENTS.md

Guidance for AI agents working on SickRock, and for agents integrating with a running SickRock server. Keep it accurate: when a change adds or alters behaviour described here, update this file in the same change.

## Project overview

SickRock is a no-code database web application builder: connect SQLite or MySQL, configure tables, views, dashboards and workflows in the browser, and use the data through the web UI, the Connect RPC API, OpenAPI or MCP. It is a Go and Vue reimplementation of the Sicroc LAMP-stack application.

- **Server:** one Go binary (`service/`) serving the Connect RPC API under `/api`, MCP at `/mcp`, `/openapi`, `/llms.txt`, `/metrics` (Prometheus) and the built frontend.
- **Frontend:** Vue 3 + TypeScript single-page app (`frontend/`), built with Vite, styled with femtocrank and picocrank.
- **Database:** SQLite or MySQL, accessed through `service/internal/repo`.
- **Identity:** users, groups, roles and API keys come from [armature-iam](https://github.com/jamesread/armature-iam); health checks from [armature-health](https://github.com/jamesread/armature-health).

## Repository layout

| Path | What it holds |
| --- | --- |
| `proto/sickrock.proto` | The whole API (one `SickRock` service). Generated code goes to `service/gen`, `frontend/src/gen` and `service/gen/openapi.json`. |
| `service/main.go` | Startup: config, migrations, IAM bootstrap, routes, background jobs. |
| `service/internal/server` | Connect handlers (`server_<area>.go`) and access checks. |
| `service/internal/repo` | Database access, one file per area. |
| `service/internal/iam` | Auth layer, API key scopes, procedure → permission map. |
| `service/internal/health` | SickRock's own health checks. |
| `service/internal/mcp` | The `/mcp` tools. `service/cmd/sickrock-mcp` is a standalone stdio MCP server using an API key. |
| `service/internal/uiusage`, `activitybundle` | UI usage logs and the admin activity log bundle. |
| `service/migrations/{sqlite,mysql}` | SQL migrations, applied at startup. |
| `frontend/src/views`, `components`, `composables`, `utils` | Pages, components, composables, and pure logic with its Vitest tests. |
| `integration-tests/` | Playwright tests against a built server. |
| `docs/` | Antora user documentation. |
| `var/marketing/screenshots` | Reproducible README screenshots (`make screenshots`). |

## Build, test and lint

```bash
make proto-generate     # after editing proto/sickrock.proto (needs buf)
make service-build      # go build -> service/tmp/sickrock
make service-run        # go run the server
make test               # go test ./... and vitest
make lint               # buf lint, go vet + gofmt, eslint
make frontend-build     # vite build
make integration-test   # builds both, then runs Playwright
cd frontend && npm run type-check
```

`npm run type-check` currently reports errors in files unrelated to most changes; make sure a change adds none.

## Making changes

- **One logical change per commit or PR**, with conventional commit messages (`feat(calendar): …`, `fix(views): …`, `chore: …`), as in the git history. See `CONTRIBUTING.md` and `AI.md`; maintainability and clean merging are reviewed hard.
- **API changes** start in `proto/sickrock.proto`, then run `make proto-generate` and commit the generated files.
- **Permissions:** every new RPC must be classified in `service/internal/iam/procedure_permissions.go`. Writes go in `writeProcedures`, so read-only API keys refuse them. A procedure that needs a specific permission goes in `procedurePermissions`; self-service procedures map to `""`. Unlisted reads need `app.read` and unlisted writes need `app.access`. Admin features check `requireSystemSettings`, which accepts `system.settings` or superuser.
- **Resource access:** table, dashboard and workflow checks go through `requireTableAccess`, `requireDashboardAccess`, `requireWorkflowAccess` and `requireDataTableAccess` (`server_resource_access.go`), so that API key scopes apply.
- **Migrations:** add `NNNN_name.up.sql` and `.down.sql` to both `service/migrations/sqlite` and `service/migrations/mysql`. Test with both engines.
- **Audit:** security-relevant actions call `recordAudit` with an event type from `service/internal/audit/events.go`.
- **Built-in relations between system tables** go in `EnsureSystemTableRelations` (`service/internal/repo/system_table_relations.go`), not in SQL migrations. The physical-FK backfill only runs while `table_relations` is empty.
- **Tests:** Go tests sit beside the code (`internal/testdb.NewMigratedSQLite` gives a migrated database). Frontend logic lives in `frontend/src/utils/*.ts` with a `*.test.ts` beside it, so components stay thin.

### UI guidelines

1. **Use femtocrank and picocrank** for styling and components. Avoid new CSS rules; compose existing picocrank components instead.
2. **Dialogs:** use picocrank's `Dialog` (`v-model:open`, or a template ref typed `DialogApi` from `frontend/src/utils/dialog.ts` with `show()`/`close()`), not hand-made overlays or bare `<dialog>`s. Put the main action in its `actions` slot; a submit button reaches its form with `form="<form id>"`. The close button, Escape and a backdrop click dismiss it, so there is no Cancel button. It is a bottom sheet on narrow screens (`narrow-layout="fullscreen"` for pickers).
3. **Responsive layout:** narrow screens are 768px and below (`useIsNarrow()`, `.hide-narrow` / `.show-narrow`). Section and Header toolbars fold into a ⋮ menu when they do not fit, so:
   - keep toolbar controls as direct children (give a wrapper `display: contents`);
   - give icon-only buttons an `aria-label` (shown as the menu label);
   - do not hide toolbar buttons on phones.

   Use `.action-row` for groups of buttons, and `dvh` (after a `vh` fallback) for viewport heights. Put a group that belongs together (previous / today / next) in a `role="group"` element, and a button with its companion in a `.toolbar-split` element (separate items in the ⋮ menu). Use `<Section fill>` for a section whose body should take the remaining height and scroll inside.
4. **Picocrank building blocks:** `Combobox` for searchable selects, `ContextMenu` for right-click and button menus, `showNotificationPopup` for confirmations, and Table's `filtered-rows-change` for "the rows shown". A Table header with `label: ''` is blank (name it with `ariaLabel`). Tables, menus and popovers work inside a modal `Dialog`.
5. **Downloads of authenticated files** use `downloadAuthenticated` (`frontend/src/utils/download.ts`).

## Integrating with SickRock

Everything is on the app's base URL and uses the same authentication: an **API key** (`Authorization: Bearer <key>`) or a **session** (`Session-Token` header).

- **Connect RPC API:** `/api`. **OpenAPI 3.1:** `/openapi`. **LLM index:** `/llms.txt`.
- **MCP:** `GET/POST /mcp`, Streamable HTTP; point the client (Cursor, Claude, …) at `https://your-host/mcp` with the API key. No separate process is needed. Tools: `sickrock_ping`, `sickrock_get_navigation`, `sickrock_get_table_configurations`, `sickrock_get_database_tables`, `sickrock_get_table_structure`, `sickrock_list_items`, `sickrock_get_item`, `sickrock_create_item`, `sickrock_edit_item`, `sickrock_delete_item`, `sickrock_list_notifiable_users`, `sickrock_notify_users`, `sickrock_list_rollups`, `sickrock_run_rollup`. MCP tools check their Connect procedure with `iam.AuthorizeProcedure`.

### Useful RPCs by area

- **Schema:** `GetDatabaseTables`, `CreateTableConfiguration`, `GetTableStructure`, `AddTableColumn`, `ChangeColumnType`, `ChangeColumnName`, `DropColumn`, `CreateForeignKey`.
- **Views and dashboards:** `GetTableViews` (each view's `layoutJson` and the caller's `userDefaultViewId`), `CreateTableView`, `UpdateTableView`, `SetUserDefaultTableView`, `SetTableDefaultView`, `GetDashboards`.
- **Data:** `ListItems`, `GetItem`, `CreateItem`, `EditItem`, `DeleteItem`, `AddItemQuantity`, `GetMostRecentlyViewed`, `GetSystemInfo`.
- **Auth:** `CreateAPIKey`, `UpdateAPIKey`, `GenerateDeviceCode`, `ValidateToken`, `ResetUserPassword`.

`ListItems` adds synthetic `srCreatedRelative` and `srUpdatedRelative` fields, which are seconds relative to now, next to `srCreated`, `srUpdated` and `additionalFields`. A table with an `sr_updated` column has it set to the current time on every update.

### API key scopes

A key may be read-only, may expire (`api_keys.expires_at`), and may be limited to some of its owner's permissions (`restrict_permissions`, `api_key_permissions`). It may also be limited to some tables, dashboards and workflows (`restrict_resources`, `api_key_resources`), keyed by table configuration name, dashboard name or workflow id. The owner's current access is always the ceiling.

- `service/internal/iam/apikeyscope*.go` holds the scope and a middleware that runs after armature-iam authenticates a request (`AuthLayer.WrapHandler` / `WrapMCPHandler`).
- The middleware refuses:
  - expired keys;
  - writes from read-only keys (anything not named `Get…` / `List…` / …);
  - procedures whose permission the scope leaves out;
  - key management from any key.
- It also narrows the request's RBAC to the scope, so `requireSystemSettings` and other checks in plain HTTP handlers respect it, and puts the scope in the context (`iam.APIKeyScopeFromContext`).
- `GetAPIKeys` also returns the permissions and resources a scope can be chosen from. UI: `UserAPIKeys.vue` with `ApiKeyScopeFields.vue`.

## Feature reference

### Access control

- Global permissions: `table.view`, `table.insert`, `table.edit`, `table.delete`, `workflow.view`, `workflow.start`, `dashboard.view`, plus per-resource rows in **`rbac_resource_grants`** (scoped by IAM group). Admin permissions come from armature-iam (`system.settings`, `users.*`, `usergroups.*`, `rbac.*`), along with `audit.view`, `exports.manage`, `notifications.send` and `rollup.run`.
- System roles: **`viewer`** (`app.read`, `exports.view`, `table.view`, `workflow.view`, `dashboard.view`) is read-only; **`member`** adds write capabilities. Assign them to groups and grant resources via `rbac_resource_grants` (seeded for **Everyone** on migrate).
- **`GetNavigation`** omits links the user cannot view.

### Sidebar apps

Navigation links from `table_navigation` can be grouped into collapsible sidebar sections.

- Create rows in **`apps`** (system table **`table_apps`**) and assign links in **`app_navigation_links`** (`table_app_navigation_links`). Unassigned links appear under **Ungrouped**; the **System** section is hardcoded for admin links.
- An app's item page has a **Create app table** link (`/admin/table/create?navigationAppId={id}`). Its **Navigation links** panel lists, adds, edits and removes the app's links.
- That panel comes from built-in relations (`app_navigation_links.app_id` → `table_apps`, with a pull-through of the navigation item's `name`, and `navigation_item_id` → `table_navigation`), added at startup by `EnsureSystemTableRelations` when missing.

### Table views

View types: `table`, `calendar`, `ticklist`, `weeklyplan` and `cards`. Type names live in `frontend/src/utils/viewTypes.ts`, shared by the view editor and the **Views** dialog.

- **Storage:** column visibility, order and sort are in `table_view_columns`. Filters, group-by, page size, column priorities and the type-specific settings below are a JSON object in `table_views.layout_json`. The view editor keeps the existing `layout_json` when saving.
- **PicoCrank Table** is given `viewControlMode="callbackControlled"` with server-backed `viewSettings` hooks (`frontend/src/composables/useServerTableViewSettings.ts`), so views never go to browser localStorage.
- **Defaults:** each user may pick their own default view (`table_view_user_defaults`). Otherwise the table-wide `is_default` view is used, else the first view. Any view type can be a default.
- **Views dialog** (`ViewsButton.vue`): lists each view with its type and has a **Default…** menu on each saved view:
  - *Open on this view (just me)*;
  - *Make default for everyone* (`SetTableDefaultView`, for users who may edit the table).

  It tags views **Default** and **Yours**. In design mode each saved view (not the built-in All Columns) has an **Edit** button.
- **Conditional formatting** (`utils/conditionalFormatting.ts`) is shared by the table, calendar and weekly plan views. Every matching style rule of a row applies, and the higher priority wins.

#### Weekly plan

`WeeklyPlanComponent.vue`, logic in `frontend/src/utils/weeklyPlan.ts`. It shows a week as a grid with a column per day and a row per slot (days stack on phones). It is configured under `weeklyPlan` in `layout_json`:

```json
{"weeklyPlan":{"dateColumn":"datetime","slotColumn":"","itemColumn":"recipe","slots":[{"label":"Breakfast","time":"08:00","keywords":"breakfast"},{"label":"Lunch","time":"12:30"},{"label":"Dinner","time":"18:00"}],"weekStartsOn":1}}
```

- **Placement:**
  - A row's day comes from `dateColumn`.
  - Its slot comes from `slotColumn` (matched against slot labels). When `slotColumn` is empty, it comes from the time of day in `dateColumn`: the last slot whose time is not after it.
  - Rows are loaded with `ListItems` and filtered to the week on the client.
- **Items:** `itemColumn` fills the slot.
  - When it is a relation, entries show the referenced row's name and first image column. New entries are picked from that table in `RowPickerDialog.vue` (see *Related-row picker*).
  - A slot's optional `keywords` fill in the picker's search.
  - The picker's **Create <row name>** puts the new row straight into the slot.
- **Editing:**
  - Adding writes the day and slot time (and the slot label). Dragging an entry to another cell edits those columns. Removing deletes the row.
  - Right-click menu (`ContextMenu`): **Duplicate** (a new row copying every column except `id`, `sr_created` and `sr_updated`), **Open**, **Edit** and **Remove**.
- **Display:** `detailColumns` (e.g. `["note"]`) are shown under each entry, styled by the table's conditional formatting. For example, a note rule *starts with* `James:` → blue text marks James's meals.
- **Ask columns:** `askColumns` (e.g. `["who"]`, plain columns only) are filled in as an entry is added, in the picker (`AskColumnsFields.vue`, in `RowPickerDialog`'s `before-search` slot) or the inline add form.
  - They offer the values most recently used in that column (`recentColumnValues`, newest rows first) as one-click choices, styled by conditional formatting.
  - Each starts on the newest row's value and keeps what was entered for the next add.
  - The picker's search is a labelled **Search** field in the same `FormLayout`.
- **Copy from week…** (`CopyWeekDialog.vue`, `copyWeek`) copies another week's entries into the shown week, keeping weekday, time, slot and columns. An entry whose cell already holds the same item is skipped, so copying twice adds nothing.
- **Notify…:** `notifyUserIds` lists the users the toolbar's dialog ticks by default (see *User-to-user notifications*). Its link opens the view on that week with `?view={viewId}&week=YYYY-MM-DD`: TableView reads `view`, the weekly plan reads `week`.

#### Cards

`CardsComponent.vue`, logic in `frontend/src/utils/cardsView.ts`. It shows rows as a grid of cards linking to each row, with a search over the title and the details shown.

```json
{"cards":{"imageColumn":"main_picture","titleColumn":"name","detailColumns":["sr_created"],"size":"medium"}}
```

- `imageColumn` is an image column shown across the top; leave it empty for none.
- `titleColumn` is the card title; when empty, the row's name, title or id is used.
- `detailColumns` holds up to four columns.
- `size` is `small`, `medium` or `large`.

#### Tick list

`TickListComponent.vue`, logic in `frontend/src/utils/tickList.ts`, settings in `TickListSettings.vue`. It shows rows as tiles, ticked off with state shared on the server (`tick_list_state`).

```json
{"tickList":{"labelColumn":"ingredient","detailColumns":["quantity","unit"],"sortColumns":["ingredient"],"groupColumn":"ingredient.aisle","imageColumn":"ingredient.picture"}}
```

- **Column paths:** each setting is a column, or `relation.column` for a column of the referenced row. A relation column on its own shows the referenced row's name.
- **Details:** up to four, joined with spaces under the label.
- **Order and grouping:** tiles are sorted by the group column, then by up to three sort columns (naturally, with empty values last). `groupColumn` puts tiles under headings; rows without a value go under "Other".
- **Images:** `imageColumn` is an image column of the table or of a referenced row (the settings offer only image columns). Rows without one get a placeholder.
- **Progress:** `showProgress: true` shows "N of M ticked" with a progress bar.
- **Menus:** right-click gives **Open** and, for users who may delete, **Delete** (after confirming). The toolbar has **Export**, like the table view.
- **No settings:** the name or title is shown, in table order.

### Relations

#### Related-row picker

In create and edit forms (`InsertRow.vue`), a relation or user field is picocrank's `Combobox`. It matches the referenced rows' name or title and lists at most 50; a "N more…" item opens the dialog. Next to it, **Browse…** opens `RowPickerDialog.vue`.

- **Search:** covers the name and the details shown. The dialog highlights the current value and offers **None** for optional fields. Arrow keys and Enter pick.
- **Recents:** rows recently picked for that table are listed first. They are kept per user in `localStorage`, at most 8, as a per-browser convenience.
- **List layout:** a picocrank `Table`, 50 rows a page, with column filters and column options. Filters narrow the search's matches and reset when the dialog opens. It shows the name, up to three visible columns of the table's default table view (else its first plain columns) and the id.
- **Tile layout:** used when the referenced table has a Cards view (its image and detail columns) or an image column. Tiles show at most 200 matches.
- **Create <row name>:** shown when the user may insert into that table and it has no `create_delegate`. It shows the table's insert form with the name filled in from the search, and selects the new row.
- **Code:** `frontend/src/utils/rowPicker.ts` (layout, options, recents) and `frontend/src/composables/useRowPicker.ts`, which loads a table's picker settings once and is also used by the weekly plan.

#### Quick add

A quick add row under a relation's related-rows panel, on the parent's item page, for typing child rows one after another (e.g. a recipe's ingredients).

- **Setting:** the **Quick add** tab of **Manage relation** (`ManageRelationDialog.vue`). The other tabs are **General** (the title, and whether related rows get their own section or are absorbed into the item) and **Columns** (pull-through and calculated columns).
  - It is stored as JSON in `table_relations.quick_add_json` (migration 0067), e.g. `{"enabled":true,"columns":["ingredient","quantity","unit"],"createMissing":true}`.
  - It is returned as `ForeignKey.quick_add_json` and set with `UpdateTableRelation`: an empty string clears it, and leaving it out keeps it.
- **Columns:** `columns` lists the related table's columns in order. When it is empty, every writable column except the link to the parent is shown.
- **Relation columns:** typed by name and matched against the referenced table's rows, by `name` or `title` (ignoring case) or by `#id`.
  - With `createMissing`, a name that matches no row creates that row (in its `name`, else `title` column) before the child row is added.
  - **Browse…** fills in the chosen row's name (or `#id` when another row has the same name) and moves to the next input. A row created there is chosen too.
- **Keyboard:** Enter adds the row, clears the inputs and puts focus back on the first one. A `showNotificationPopup` (with `<NotificationPopups />` mounted in `App.vue`) confirms it.
- **Visibility:** shown only to users who may insert into the related table.
- **Code:** `QuickAddRow.vue` (in `TableComponent`'s `footer` slot), `frontend/src/utils/quickAdd.ts`, and on the server `service/internal/repo/relation_quick_add.go`, which validates and normalises the setting.

### Table configuration options

- **Row actions:** `table_configurations.row_actions` is an optional JSON array of links shown on a row's item page, e.g. `[{"label":"Create app table","path":"/admin/table/create","query":{"navigationAppId":"{id}"},"icon":"Add01Icon"}]`.
  - `{id}` is the row's primary key and `{column}` any row field. `fromTable` / `fromRowId` are always appended so the target can return to the row.
  - Returned as `rowActions` by `GetTableStructure`.
  - System table defaults are seeded only while the column is NULL, so user edits are kept. When a default changes, list the old one in `previousRowActions` (`service/internal/repo/repo.go`) so unedited rows are updated at startup.
  - Related-panel inserts go to the related table's `create_delegate` (with the parent context query) when it has one.
- **Default export view:** `table_configurations.default_export_view_id` (migration 0070) is the view a table's **Export** page (`ExportView.vue`) starts on. It is a view id, `-1` for All Columns, or NULL for the table's default view (else its first view, else All Columns). A deleted view falls back the same way (`initialExportViewId` in `frontend/src/utils/exportView.ts`).
  - It is set on the table structure page's **Export** section (`TableExportSettings.vue`, RPC `SetTableDefaultExportView`, which needs edit access and accepts only the table's own views), or in the table configuration record's edit form (`TABLE_VIEW_FIELDS`).
  - `GetTableStructure` returns it as `default_export_view_id`.
  - Exports (CSV, plain text, YAML) write a relation column as the referenced row's `name`, else its id (`exportCellValue` in `frontend/src/utils/exportValues.ts`).
- **Bulk entry:** `table_configurations.bulk_entry_json` adds a **Bulk entry** toolbar button (`/table/{tc}/bulk-entry`, `BulkEntryView.vue`) for entering many rows quickly. Rows can come from a keyboard-wedge barcode scanner or a phone camera (native `BarcodeDetector`, else the `barcode-detector` zxing-wasm ponyfill, loaded on demand and served locally).
  - Example: `{"scan_column":"barcode","quantity_column":"quantity","match_columns":["expirydate"],"fields":["title"],"save_on_scan":false}`.
  - With `quantity_column`, each entry calls `AddItemQuantity`. In one transaction, it adds to the newest row whose scan and match columns are equal (a blank value matches NULL) or creates that row. A negative quantity takes stock away, never below zero.
  - Without `quantity_column`, every entry is a new row.
  - `fields` are filled in from the newest row with the same code.
  - Unknown column names are dropped, and an unknown `scan_column` turns bulk entry off.

### Images

A column of type `image` (Add column → Image; stored as `BIGINT` with the `image` column semantic) holds an id from the **`images`** system table (`table_images`, admin only). That table records each file's `mime_type`, `size_bytes`, `width`, `height`, `sha256`, `original_filename`, uploader, and the `table_configuration` / `column_name` it was uploaded for.

- **Storage:** files live in `images_dir` (`SICKROCK_IMAGES_DIR`; default `<configdir>/images`, `/config/images` in the container, else `../tmp/images`) under random names (`service/internal/images`).
- **Upload:** `UploadImage` (page id, column name, bytes, filename) needs insert or edit access to the table and an image column. It accepts JPEG, PNG, GIF and WebP up to 15 MiB (never SVG) and returns the image. The row's column is then set with `CreateItem` / `EditItem`.
- **Serving:** `GET /api/images/{id}` serves the file to callers with view access to the owning table (otherwise 404). The SPA fetches it with the session token into an object URL (`frontend/src/utils/images.ts`).
- **UI:** `ImageField.vue` can:
  - upload a file;
  - take a photo with the browser camera (`getUserMedia`, `useCameraCapture.ts`);
  - paste an image, either with the **Paste** button (reads `navigator.clipboard`) or with Ctrl+V while focus is in the field.

  Camera and the Paste button need HTTPS or localhost.
- Files replaced or cleared on a row are not deleted yet.

### Home page layout

Each user can customise their own home page. In design mode, **Edit home** at the bottom of the home page (`HomeView.vue`, editor `HomeLayoutEditor.vue`, logic `frontend/src/utils/homeLayout.ts`) reorders sections (picocrank `ReorderList`), shows or hides each one, and chooses bookmarks to show as **Quick access** buttons.

- **Sections:** `quick-access`, `welcome`, `shared-calendars`, `workflows`, `recently-viewed`, plus `bookmarks` (all bookmarks) and `pages` (every sidebar page), which start hidden.
- **Storage:** JSON in `user_accounts.home_layout_json` (migration 0065; NULL is the default) via `GetHomeLayout` / `SetHomeLayout` (self-service), e.g. `{"sections":[{"id":"quick-access","visible":true},{"id":"welcome","visible":false}],"quickAccess":[3,1]}`. `quickAccess` holds bookmarked navigation item ids.
- Unknown sections are dropped, and sections a stored layout does not mention appear in their default place, so add new sections to `HOME_SECTIONS`.

### Display names

Each user can set a **display name** (**User preferences → Profile**, `UserPreferences.vue`). It is shown in picocrank's header and the user control panel's welcome instead of the username (`authStore.shownName`).

- Stored in `user_accounts.display_name` (migration 0069; NULL shows the username).
- Saved with `SetDisplayName` (self-service), which trims it, allows at most 64 characters and no control characters, and clears it when blank.
- `Init` (`current_display_name`) and `ValidateToken` (`display_name`) return it, so the header has it however the session starts.
- Usernames stay the identity everywhere else: sign-in, IAM, recents and UI usage logs.

### Read-only calendar exports

Authenticated users can open **`/exports/{slug}`** (e.g. `/exports/free_weekends`).

- Definitions live in **`read_only_calendar_exports`**, managed via the system table **`table_read_only_exports`** (Control Panel → Read-only calendar exports).
- Each row defines:
  - the source table configuration and an optional calendar `table_view_id`;
  - server-side `where_json` filters (supports `%` LIKE patterns);
  - a `weekends_only` post-filter;
  - `display_mode` (`full` or `free_busy`);
  - `allowed_group_ids` (JSON array of IAM group ids).
- Data is loaded only through `GetReadOnlyCalendarExport` (slug only: clients never send table names or arbitrary `where` clauses).
- OAuth login providers can be advertised via Init (`SICKROCK_OAUTH_PROVIDERS` JSON env). The group ACL applies to OAuth users the same as to local users.

### User-to-user notifications

One user can notify others, e.g. that a week's plan is ready (**Notify…** on a weekly plan view, `NotifyUsersDialog.vue`).

- **Who:** senders need `notifications.send` (given to `member` and `superuser`). They may notify only users who share an IAM group with them (`ListNotifiableUsers`, `repo.ListNotifiableUsers`). Everyone is in **Everyone** by default, so remove users from it to limit this.
- **Delivery:** each recipient gets the `user.notified` event (*Notified by another user*) on the channels they subscribed to it on their Notifications page, never anyone else's (`NotificationService.SendToUser`). Events in `targetedEvents` (`service/internal/notifications`) are refused by the broadcast `SendNotification`. The message is `sender: title`, then the message and an absolute link.
- **API:** `NotifyUsers` (`recipient_user_ids`, `title`, optional `message` and `link_path`) returns, per recipient, `sent`, `not_subscribed` or `failed`.
  - Limits: 1–20 recipients, a 200-character title, a 2000-character message, a link that is a path on this site, and 30 recipients per sender per hour (in memory).
  - The link's origin comes from the request (`WithRequestOrigin`, honouring `X-Forwarded-Proto` / `X-Forwarded-Host`).
  - MCP: `sickrock_list_notifiable_users`, `sickrock_notify_users` (recipients by username).
- **Test notifications:** each channel on the Notifications page (`UserNotifications.vue`) has **Send test notification**. `SendTestNotification` (`channel_id`, self-service, only the caller's own channels, active or not) sends `notifications.TestNotificationMessage`. When delivery fails it returns `success` false with the reason, shown in a notification popup. Limit: 10 per user per hour (in memory). Errors from the Telegram sender never include the request URL, which holds the bot token.
- Notification channels and subscriptions reference `user_accounts` (migration 0063).

### Rollups

A **rollup** gathers the detail rows owned by a set of source rows, groups and sums them, and **replaces the rows it wrote to a target table last time** with the result. Rows added to the target any other way (e.g. extras typed onto a shopping list) and their ticks are kept. It is generic: a meal plan (source) through each recipe's `recipe_ingredients` (detail) to a `shopping_list` (target); or packing lists from planned trips; or parts from planned builds.

- **Definitions:** the `rollups` table (migration 0066), managed as the system table **`table_rollups`** (Control Panel → Rollups; `system.settings`). Columns:
  - `name`, `source_table`;
  - `source_link_column`: the source column holding the owner id the details reference, or empty when the details reference the source rows themselves;
  - `detail_table`, `detail_link_column`;
  - `group_columns_json` (e.g. `["ingredient","unit"]`), `sum_columns_json` (e.g. `["quantity"]`);
  - `target_table`;
  - `column_map_json`: optional, detail column → target column; the same name otherwise;
  - `count_column`: optional, the target column for how many source rows fed each group.
- **Running** (`service/internal/repo/rollups.go`, in one transaction):
  1. Read the matching source rows.
  2. Count each owner once per source row, so a recipe planned twice doubles its ingredients.
  3. Read the detail rows of those owners, and group them, summing as decimals.
  4. Delete the target rows the rollup wrote last time, with their tick-list state. These are recorded in `rollup_rows` by rollup and target table (migration 0071).
  5. Insert one row per group, sorted by the group values, and record them.

  Rollups that ran before migration 0071 (`rollups.rows_tracked` 0) replace every target row once more, then record theirs. Detail rows whose group columns are all empty, and values that are not numbers, are left out and reported in `skipped`. Every column name is checked against the real tables before any SQL runs. A system table, or the rollup's own source or detail table, is refused as a target.
- **API:**
  - `ListRollups` (`source_table` optional) lists only rollups whose source the caller may view.
  - `RunRollup` takes `rollup_id`, plus optional filters that only narrow the rollup's own source rows: a `date_column` with wall-clock `from`/`to` bounds (end exclusive), exact-match `where` filters, and `source_ids` primary keys with `limit_to_source_ids`.
  - `RunRollup` needs `rollup.run` (given to `member` and `superuser`), view access to the source and detail tables, and insert **and** delete access to the target. Read-only API keys cannot call it.
  - MCP: `sickrock_list_rollups`, `sickrock_run_rollup`.
- **UI:** `RollupButtons.vue` shows a button for each rollup that starts from the table, on the table toolbar and on weekly plan views.
  - From the table toolbar, a run covers every row, or only the rows the current filters show. picocrank's Table reports those rows (`filtered-rows-change`, turned into ids by `rollupSourceIdsFrom` in `frontend/src/utils/rollups.ts`), and they are sent as `source_ids` with `limit_to_source_ids`, at most 20,000.
  - From a weekly plan, a run covers the shown week, using the view's `dateColumn`.
  - The button opens a confirmation dialog, and the result links to the target table.
- **Shopping-list example**, shopped from a Tick List view of `shopping_list`: `{"name":"Shopping list","source_table":"meal_plan","source_link_column":"recipe","detail_table":"recipe_ingredients","detail_link_column":"recipe","group_columns_json":"[\"ingredient\",\"unit\"]","sum_columns_json":"[\"quantity\"]","target_table":"shopping_list"}`. Here `shopping_list` has `ingredient` (a relation to `ingredients`), `unit` and a decimal `quantity`.

### Health checks

SickRock runs **health checks** in the background: shortly after startup, then every `health_check_interval` (default `15m`, set via `SICKROCK_HEALTH_CHECK_INTERVAL` or `config.yaml`). Admins (`system.settings`) see the issues they find on **Control Panel → Health** (`/admin/health`), with an issue count on the sidebar's System → Health link. Issues are stored in `health_issues` and check runs in `health_check_runs`. A new warning or error sends the opt-in `health.issue_raised` notification event once.

- **Engine:** the runner, issue store (`store/sqlstore`), logged-error hook (`errorlog`) and generic checks (default admin password, risky settings) come from armature-health. `service/internal/health/` holds only SickRock's own checks and `DefaultChecks`. `server_health.go` maps the library's `Service` results to protobuf.
- **Adding a check:** implement `armhealth.Check` (`ID()`, `Title()`, `Run(ctx) ([]armhealth.Issue, error)`) in a new file in `service/internal/health/`, and add it to `DefaultChecks` in `checks.go`. Put database queries in `service/internal/repo/health_checks.go`. Checks every app needs belong in armature-health instead.
- **Issues:**
  - `Key` must be stable for the same problem across runs (e.g. `nav:42`). An issue no longer returned is resolved, and one that recurs later is a new issue.
  - Severity: `error` for things that break the app or security, `warning` for broken configuration, `info` for advice. Only warnings and errors are notified and counted.
  - Set `Link` to the frontend path where the problem can be fixed.
- **Failures:** a check that returns an error (or panics) is recorded as failed and keeps its previous issues.
- **Logged errors:** a logrus hook (`errorlog.ErrorLog`, created in `main.go` and also given to the server with `SetErrorLog`) groups error-level log lines by fingerprint for the `logs.recent_errors` check.
- **API:** `ListHealthIssues`, `GetHealthSummary`, `RunHealthChecks`, `AcknowledgeHealthIssue` (all require `system.settings`).

### UI usage tracking

Users can opt in to logging their own navigation, to find navigation loops, hot spots and places to optimise: **user control panel → UI usage** (`/user-ui-usage`, `UserUiUsage.vue`), option **Track and log UI usage** (`user_accounts.ui_usage_tracking`, migration 0064).

- **Client:** `frontend/src/composables/useUiUsageTracking.ts`, logic in `frontend/src/utils/uiUsage.ts`, installed in `App.vue`. It records route changes (`router.afterEach`; back/forward navigation is labelled as such) and clicks on links and buttons in picocrank's sidebar (`#picocrank-sidebar`) and header (`<header>`). It never records page content or anything typed, except feedback.
- **Feedback:** while tracking is on, a header button (`FeedbackDialog.vue`) records a note against the current page, saved in the log after the navigation that led to it.
- **Sending:** events wait in `localStorage` (per user, at most 500) and are sent with `RecordUIUsage` every 30 seconds and when the page is hidden. Tabs send one at a time (Web Locks), and sent events are removed by identity.
- **Server:** `service/internal/uiusage` appends events to `<ui_usage_dir>/user-<id>.jsonl` (`SICKROCK_UI_USAGE_DIR`; default `<configdir>/ui-usage`, `/config/ui-usage` in the container, else `../tmp/ui-usage`), keeping the newest 1000 lines. Recording is idempotent: an event the log already holds is skipped. Events from a user who has not opted in are dropped and the client is told to stop.
- **Line format:** one JSON object per line with `ts`, `version` (the app version the client loaded, else the server's), `session` (random per page load), `kind` (`route`, `sidebar`, `header` or `feedback`), `from`, `to`, `label` and `text` (feedback only).
- **Sharing with administrators:** a second, separate opt-in on the same page, **Share with administrators** (`user_accounts.ui_usage_bundle_sharing`, migration 0072, off by default). It lets administrators include the log in the activity log bundle. Tracking does not imply sharing; the bundle holds a user's log only while both are on. The control is disabled while tracking is off.
- **API:** `GET /api/ui-usage.jsonl` downloads the signed-in user's own log. `GetUIUsageSettings` (with `tracking_enabled` and `bundle_sharing_enabled`), `SetUIUsageTracking`, `SetUIUsageBundleSharing` and `ClearUIUsageLog` manage it. All are self-service.

### Activity log bundle

Administrators (`system.settings`) download one zip of what the server knows about how it is used and where it goes wrong, to hand periodically to an agent (or a person) looking for things to fix and improve. It is the only way this data leaves the server, and nothing sends it anywhere automatically.

- **UI:** Control Panel → **Activity log bundle** → **Download bundle** (`ControlPanel.vue`).
- **Endpoint:** `GET /api/activity-log-bundle.zip` (`server_activity_bundle.go`), with the same session or API key auth as the API. It returns 401 when not signed in and 403 without `system.settings`; an API key's scope must include it. Each download is audited as `activity_log_bundle.download`.
- **Contents** (`service/internal/activitybundle`, layout version `FormatVersion`):
  - `manifest.json`: generation time, app version and commit, each file with its record count, and notes on anything left out (e.g. health checks not running).
  - `README.md`: describes every file, for whoever reads the bundle.
  - `health/issues.jsonl`: all health issues, including resolved and acknowledged ones.
  - `health/checks.jsonl`: each check with its last run.
  - `health/recent-errors.jsonl`: errors logged in the last 24 hours, read live from the error log hook, so they are fresher than the stored issues.
  - `ui-usage/user-<id>.jsonl`: the UI usage log of each user who has *both* tracking and **Share with administrators** on at download time (`repo.UIUsageBundleUserIDs`). A user who turned either off is left out even if their log is still on disk.
- **Privacy:** users appear only by numeric id, never by username. Keep it that way when adding to the bundle.

### Installable app (PWA)

- **Manifest:** `GET /manifest.json` is built by the server (`service/internal/pwa`) from `frontend/public/manifest.template.json`, named after the instance's `appTitle` setting (`table_settings`). It is sent as `application/manifest+json` with `Cache-Control: no-cache`, and `frontend/index.html` links to it; the template itself is not served. Its `id` is fixed, so renaming an instance does not create a second app. iOS takes the name from the `apple-mobile-web-app-title` meta tag, kept in step by `syncAppTitleMeta` (`frontend/src/appTitle.ts`).
- **Service worker** (`frontend/public/sw.js`, registered with `updateViaCache: 'none'`, served with `Cache-Control: no-cache`):
  - Hashed `/assets/*` files are cache-first. Page loads are network-first and refresh the cached app shell.
  - Offline, home and `/table/*` pages open from the shell, and other pages show `offline.html`.
  - Only 200 responses of the expected kind are cached, never HTML in place of a script, image or manifest.
  - `/api/`, `/mcp`, `/openapi`, `/llms.txt` and `/metrics` bypass it.
  - Bump `CACHE_VERSION` when the caching rules change.
- **Server:** hashed assets are sent `immutable`, pages `no-cache`. A missing file with a static extension (`.js`, `.png`, `.json`, …) is a 404, never the SPA page.
- **Checks and tests:**
  - The `pwa.installable` health check reports problems with the deployed frontend: template, icon files and sizes, manifest link, `sw.js`, `offline.html`.
  - Tests: `service/internal/pwa` (manifest building and validation against the shipped files), `service/frontend_routes_test.go` (routes and cache headers), `frontend/src/sw.test.ts` (the service worker run against a fake browser) and `integration-tests/tests/pwa.spec.js` (Chrome's installability verdict).
  - When changing icons or the template, keep the declared sizes equal to the real image sizes; the tests check them.

## Support

- Discord: [SickRock Discord Server](https://discord.gg/jhYWWpNJ3v)
- GitHub Issues: [SickRock Issues](https://github.com/jamesread/SickRock/issues)
