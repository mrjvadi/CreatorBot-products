# Lane F: folders

Features: P-34, P-80a..f, G-5 (PARITY.md section 1.5). Migration `0006_folders.sql`.

## What it is

A tree of folders that groups codes. A folder has a title, a parent (none = top level) and a manual order among
its siblings. A code is in at most one folder (`codes.folder_id`). Depth is at most 5 levels (top level = 1).
A code is **never deleted with its folder**: deleting a folder moves its codes up.

Folder ids are `f` plus 6 hex digits (also stored as the slug column). In the bot an admin names a folder by id,
by a `Parent/Child` path, or by a title that is unique.

## Migration 0006

`folders.sort_order`, `folders.updated_at`; index `folders_children (instance_id, parent_id, sort_order, created_at)`;
index `codes_folder`; trigger `folders_tree` (before insert or update of `parent_id`) refusing a folder inside itself
or its own subtree and any branch deeper than 5 (check_violation, which the store maps to `ErrInvalid`).
No new table, so the 0001 tenant policy and grants still cover it. The parent link is the existing composite FK
`(instance_id, parent_id)`, so a folder or code cannot point at another instance's folder.
Isolation test: `migrations/isolation_test.d/0006_folders.sql` (rerunnable).

## Rules (`internal/code/folder.go`, pure)

`Tree` (index, depth, height, path, subtree), `CheckCreate`, `CheckMove`, `CheckOrder` (a reorder must be a
permutation of the level), `Resolve` (id, path or unique title), `DeleteMode`.

## Store (`internal/store/folders.go`)

`Folders`, `FolderTree`, `Folder`, `CreateFolder`, `RenameFolder`, `MoveFolder`, `ReorderFolders`, `PlaceFolder`,
`DeleteFolder(mode)`, `MoveCodes`, `FolderCodes`, `BrowseFolder` (user side). Every change locks the instance's folder
rows (`select ... for update`) and checks the tree in the same transaction, so two admins cannot create a cycle
together (test with two goroutines). Delete modes:

| Mode | Effect |
|---|---|
| `forbid` (default) | refused with `ErrFolderNotEmpty` (409) while it has subfolders or codes |
| `parent` | subfolders and codes move up one level, only this folder is deleted |
| `cascade` | the folder and every subfolder are deleted, **all their codes move to the deleted folder's parent** |

## Bot

Admin, `/folder` (permission `manage_codes`; anyone else sees "unknown command"). `/move` is Lane A's (items of one code).

| Command | Does |
|---|---|
| `/folder ls [folder]` | the tree with ids and counts, or one folder with its subfolders and codes |
| `/folder new <parent\|root> <title>` | create |
| `/folder rename <folder> <title>` | rename |
| `/folder mv <folder> <parent\|root>` | move a folder (cycle and depth refused with a sentence) |
| `/folder order <folder> <position>` | place among siblings, 1 = first |
| `/folder rm <folder> [parent\|cascade]` | asks yes/no (`fd:` buttons); a non-empty folder with no mode is refused and the two modes are explained |
| `/folder move <code> [<code>...] <folder\|root>` | put codes in a folder |

User, `/folders` (public) and the `fo:` buttons: `fo:o:<folder|->:<page>` opens a folder (10 codes per page, up button),
`fo:c:<code id>` gets a code through the normal redeem, so every gate is still checked.

**No leaks (UP-04).** The user has passed no gate, so `BrowseFolder` lists only codes that ask nothing of them
(enabled, no channel, no password, no paid access, not expired, at least one file: the same test as inline search).
A folder is shown only if it, or something under it, has such a code; opening any other folder by id answers exactly
like a missing folder, and the folder's name is never sent. While any mandatory library lock is on (Lane C,
`libraryGatesEverything`) every code is gated, so browsing and the `fo:c:` button show nothing, like inline search.
Tests cover gated-only folders, nested gated folders, forged buttons, optional vs mandatory library locks.

## API (`internal/web/folders.go`; read: codes or stats, write: manage_codes)

| Route | Notes |
|---|---|
| `GET /api/folders` | `{folders[{id,title,parent_id,sort_order,codes,...}], root_codes, max_depth, max_title}` |
| `POST /api/folders` | `{title, parent_id}` -> 201 |
| `PUT /api/folders/order` | `{parent_id, order[]}`; not a permutation -> 400 |
| `PUT /api/folders/{id}` | `{title?, parent_id?}` ("" = top level) |
| `DELETE /api/folders/{id}?mode=forbid\|parent\|cascade` | 409 when not empty in forbid mode |
| `GET /api/folders/{id}/codes` | `root` = codes in no folder |
| `POST /api/folders/move-codes` | `{slugs[], folder_id}` |
| `GET\|PUT /api/codes/{slug}/folder` | `{folder_id, path}` / `{folder_id}` |

## Panel

- `/folders` (perm `codes`, sidebar order 25, under "More" on phones): tiles, the folder tree, and a "No folder"
  node. Per folder: expand/collapse subfolders, show its codes (each with a Move button), up, down, new subfolder,
  rename, move (destinations that would make a cycle or exceed the depth are listed but disabled with the reason),
  delete (dialog with the two child-handling modes and the counts; "codes are never deleted"). **Reorder:** drag the
  grip, the up/down buttons, or Alt+Arrow on the focused folder name; each change is announced in an `aria-live` region.
  Reordering is optimistic and rolled back with a toast on error.
- States: loading skeleton, error with retry, empty (no folders), read-only (stats-only admin sees no action buttons),
  per-folder code list loading / error / empty, dialog errors inline, disabled actions (first/last cannot move,
  depth limit disables "new subfolder").
- Code page: card `pages/codes/slots/folders.tsx` (slot `cards`, order 40) with the breadcrumb and a folder select
  that saves at once. Hidden for an admin who may not read folders, error card with retry otherwise, a hint when
  there are no folders yet.
- Files: `pages/folders/{route,Folders,Dialogs,FolderSelect,tree.ts,folders.css}`, `api/folders.ts`, `i18n/folders.ts`.

## Tests

Store (real Postgres, RLS): create/rename/order, depth and cycle refusal, two admins racing a cycle, each delete mode,
code moves, cross-instance (create under, rename, delete, move code into, browse), gated browsing, paging.
Domain: tree rules, resolve, titles. Bot: command flow with confirm, permission, user browsing leak tests, mandatory-lock
rule. Web (fake store): CRUD, status codes, permission matrix. Isolation: `0006_folders.sql`.

## Known limits

- The code list (`Codes.tsx`, Lane A) is not filterable by folder: that needs a folder filter in Lane A's keyset
  `CodesPage` query. Instead each folder in the folders page lists its own codes, and the code page shows its folder.
- `/folders` has no menu button yet; Lane D's user menu can link to the `/folders` command or call `foShow`.
- Folder rows of a very large tree are all loaded at once (fine for hundreds of folders).
- The panel was built and type-checked but not screenshot-reviewed.
