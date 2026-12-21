# basa

A command-line client for Basa. It reads the same data you can see in the browser, as you, with the
same permissions.

**Internal and unstable.** No compatibility guarantees. Commands and output may change without
notice.

- [Getting set up](#getting-set-up)
- [Using it](#using-it)
- [Output](#output)
- [Exit codes](#exit-codes)
- [Rate limits](#rate-limits)
- [Sessions and security](#sessions-and-security)
- [Development](#development)

## What it deliberately cannot do

It has no administrative capability, and it never will. No database access, no running arbitrary
code, no looking at other teams' data, no migrations, no deploys, no cloud resources. Everything it
can reach, you could already reach by logging into Basa in a browser.

If you need something it refuses to do, that is a conversation with an engineer, not a missing flag.

---

## Getting set up

Three steps, in order. Steps 1 and 2 need someone else; 3 is yours.

### 1. Get API access turned on

Someone at Basa enables **API access** for your account — it is a per-user setting in the Basa admin.
Until that happens, every command will tell you access is not enabled.

### 2. Install it

Paste this into Terminal:

```bash
curl -fsSL https://raw.githubusercontent.com/Basa-Futura/basa-cli/main/scripts/install.sh | bash
```

It works out your platform, verifies the download against the published checksums, and installs to
`~/.local/bin/basa`. If that is not on your `PATH` it tells you the one line to add.

```bash
basa version          # check it worked
```

> **This works because the repository is public and publishes releases** — the installer
> authenticates with nothing, which is what makes it one line. See
> [docs/INSTALL.md](docs/INSTALL.md) for the from-source path and the reasoning.

To upgrade later, run `basa update`. basa also tells you when a new release is out — see
[Updating](#updating). (Versions up to v0.1.7 have no `update`; re-run the installer once to get past
them.)

### 3. Log in

```bash
basa auth login
```

That is the whole command — production's address is built into the binary, so there is no hostname
to look up and no environment to name. (Basa staff, who reach staging and local too, name the one
they mean: `basa auth login --env staging --url https://staging.basa.example`.)

It prints a link to an approval page in Basa and opens it for you. Approve there, and Basa mints
the token and shows it **once**, with a copy button. Copy it, come back to the terminal, and paste it
at the prompt.

On the approval page you choose what the token may do: a grid of kinds of data (contacts, deals,
projects, contracts, notifications, tags) against **View**, **Add**, **Edit** and **Remove**, starting
with nothing ticked. Tick what you will use `basa` for. The token can never do more than you can in Basa: your
role on each team still decides, and `basa me` shows what each team allows. If a command needs a box
you left unticked, `basa` names it. To change your choice, or if you lose the token, run the command
again — a fresh one costs nothing, and the old one dies on its own.

It is not echoed when you paste it, and it is never accepted as a command argument — that would
leave it sitting in your shell history.

Somewhere a browser cannot open — over SSH, say — the link still prints, and `--no-browser` skips
the attempt:

```bash
basa auth login --no-browser
```

The token goes into your macOS keychain. If no keychain is available it falls back to a file at
`~/.config/basa/credentials.json` readable only by you, and tells you it did that.

Check it worked:

```bash
basa auth status
```

---

## Using it

Run `basa` on its own at any time to see the available commands.

| Command | Answers |
|---|---|
| `basa projects list` | What campaigns are active |
| `basa projects show <id>` | Everything about one campaign |
| `basa deals list` | What is outstanding right now |
| `basa deals show <id>` | Where one deal stands |
| `basa contracts list` | What is awaiting signature |
| `basa contracts show <id>` | Where one contract stands |
| `basa contacts list` | Who is in our talent network |
| `basa contacts show <id>` | One contact's details, socials and our notes |
| `basa contacts add` | Add someone to our talent network |
| `basa contacts edit <id>` | Change our name, email or notes for someone |
| `basa contacts delete <id>` | Take someone off our talent network |
| `basa contacts tags <id>` | Add or remove a contact's tags (`--add`, `--remove`, `--set`, `--clear`) |
| `basa search <term>` | Where is that project, deal or contract, by name |
| `basa notifications list` | What is new for me |
| `basa notifications show <id>` | The full text of one notification |
| `basa notifications read <id>` | Mark one read (`--all`: every unread one); `unread <id>` undoes it |
| `basa tags list` | The team's tags, with the ids `contacts list --tag` takes |
| `basa me` | Who am I, what can I do on each team, when does my token expire |
| `basa auth login` | Store a token for an environment |
| `basa auth status` | Same as `me`, phrased as a health check |
| `basa auth logout` | Remove the stored token from this machine |
| `basa version` | Which build this is |
| `basa licenses` | Third-party licence notices, in full |

### Which environment

**If production is the only Basa you have, there is nothing to configure.** Run `basa auth login`,
approve the CLI in your browser, and you are done — production's address is compiled into the
binary, so you never type a hostname and never pass `--env`.

```bash
basa auth login          # production, no flags, no URL
basa deals list
```

**Staff hold several environments, so they name the one they mean** with `--env` (or `-e`), or by
setting `BASA_ENV`. A tool that quietly assumes production is one typo away from trouble, so `basa`
would rather ask than guess.

```bash
basa auth login --env staging --url https://staging.basa.example
basa deals list --env staging
basa deals list -e staging

export BASA_ENV=staging      # or set it once for your shell
basa deals list
```

`basa version` and `basa --help` never reach a server, so they never ask which one.

<details>
<summary>Exactly when <code>basa</code> chooses production for you</summary>

It stays silent and asks you to choose unless *all* of these hold:

- you passed no `--env` and set no `BASA_ENV`
- **production is the only environment configured on this machine.** This is the one that matters:
  the moment a second one exists, the choice is real and you are asked again. Only staff can
  configure a second one, because staging and local refuse everyone else.
- the address recorded for production at login is outside `@basafutura.com` — or nothing is
  recorded yet, on a machine that has only ever seen production
- `BASA_TOKEN` is not set — automation names its environment

Anything you say outranks it: `--env` and `BASA_ENV` always win. `basa auth login` is the one
exception to the whole rule — it defaults to production for everyone, because it is what *creates*
the identity the rule reads, and it prints the environment before asking for a token.

Passing `--url` writes that address to `config.json` and it wins over the built-in from then on,
which is how production gets pointed somewhere else without a new build.

</details>

Your environments live in `~/.config/basa/config.json`. Tokens do not — they are never written
there.

### Which team

If you belong to one team, `basa` uses it. If you belong to several, pass `--team` (or `-t`) — by
name, by a unique part of the name, or by id:

```bash
basa deals list -e staging --team "Acme Agency"
basa deals list -e staging --team acme          # a unique fragment is enough
```

A fragment matching two of your teams is an error, not a coin flip. The team in use is printed above
every result, so you can always see which one you are looking at.

`basa search` is the exception: it covers all your teams unless `--team` narrows it, and names the
team on every result (see [Search](#search)).

### Projects

A project is one campaign: a brand, a set of roles, and the deals run under it.

```
$ basa projects list -e staging --archived all
staging · Acme Agency
ID                                    NAME             BRAND              TYPE       GATE  ARCHIVED  UPDATED
9f2c0001-2222-3333-4444-555566667701  Autumn Launch    Northwind Trading  social     yes   no        2026-08-19
9f2c0002-2222-3333-4444-555566667702  Spring Campaign  Acme               social     no    no        2026-08-17
9f2c0003-2222-3333-4444-555566667703  Holiday Push     Glow & Co          affiliate  no    yes       2026-06-02
```

**Archived projects are hidden unless you ask**, the same way the Basa web app hides them. The
`--archived` flag has three settings rather than being on/off, because "only the archived ones" and
"both" are different questions:

| Flag | Effect |
|---|---|
| `--archived` | `false` for active only (the default), `true` for archived only, `all` for both |
| `--search` | Only projects whose name, or whose brand's name, contains this |
| `--limit`, `-n` | How many to show, 1–100 (default 25) |
| `--cursor` | Continue from where the previous page ended: copy it from the `Next:` line |

Columns that would say the same thing on every row are said once in the heading instead — so a page
that is all one brand loses the **BRAND** column and names the brand above the table, and the
**ARCHIVED** column appears only when a page actually holds both. **GATE** is whether the campaign
gates outreach behind a required agreement, most often an NDA.

```bash
basa projects list -e staging --archived all
basa projects list -e staging --search northwind
basa projects show 9f2c0001-2222-3333-4444-555566667701 -e staging
```

`projects show` adds the fields a list has no room for — among them the name talent sees on the
outreach surface, which is often unset, in which case they see the internal name instead.

**This is where a project id for `basa deals list --project` comes from.**

### Deals

```
$ basa deals list -e staging
staging · Acme Agency · Spring Campaign (Northwind)
2 deals · 1 Awaiting signature · 1 Outreach sent
ID     STATUS              STAGE        COUNTERPARTY  ROLE          ASSIGNED   UPDATED
EfhxL  Awaiting signature  Contracting  Sam Rivera    Lead Creator  Dana Reed  2026-08-19
gbHJd  Outreach sent       Outreach     Jordan Lee    Lead Creator  —          2026-08-19
```

Three things about that layout. When every deal on the page belongs to one project, the project and
brand are said once in the heading rather than repeated down two columns — the columns come back the
moment a second project appears. Rows sharing a status sit together, the group touched most recently
first, so a block of thirty parked deals reads as a block rather than being interleaved with live ones.
And the tally line above the table gives the shape of the list before the rows do. Heading and tally
go to stderr with the other context, so a pipeline never sees them.

**`STAGE` and `STATUS` are different things.** Stage is the coarse pipeline position and is what
`--stage` filters on. Status is the finer lifecycle the Basa web app shows, so it is the column to read
when you want the answer a colleague sees in the browser.

| Flag | Effect |
|---|---|
| `--stage` | `outreach`, `negotiation`, `contracting`, `execution` |
| `--project` | Only this project (a project id) |
| `--contact` | Only deals with this contact (an id from `basa contacts list`) |
| `--limit`, `-n` | How many to show, 1–100 (default 25) |
| `--cursor` | Continue from where the previous page ended: copy it from the `Next:` line |
| `--all` | Every page, not just the first. Cannot be combined with `--limit` |

```bash
basa deals list -e staging --stage contracting
basa deals list -e staging --contact 9f3c2a4e-0d51-4b7e-9a6b-2f1c8e7d5a10
basa deals show EfhxL -e staging
```

**One person's deals** is `--contact`. Every row is then the same person, so their name moves into the
heading (`staging · Acme Agency · with Ana Souza`) and the COUNTERPARTY column goes. That's unless your team
renamed them on one deal: then the column stays and the heading names the contact id. The filter needs
access to your team's contacts; without it the server refuses and `basa` exits `4`. `basa deals show` prints the
deal's **Contact** id, so you can go from a deal to `basa contacts show` and back. It reads "not
available" when the person isn't one of your team's contacts, or you can't see the team's contacts.

If more deals match than are shown, it says so — a partial list is never left looking complete — and
`--all` fetches the rest, following the server's cursor page after page at its largest page size.
With `--json`, `--all` prints every page's deals in one envelope, as a single last page: `meta.has_more`
is `false` and there is no cursor.

**Every list is read forward, a page at a time.** There is no page number and no total: when there
is more, it says `There are more. Next: --cursor …`, with nothing after the cursor so it can be
copied as it stands, and running the same command with that `--cursor` shows the next page. Keep the other filters as they were (`--limit` may change);
a cursor used with different ones is refused, and so is one that was not copied whole.

### Contracts

"What is awaiting signature" is `--status ready_for_signature`.

```
$ basa contracts list -e staging --status ready_for_signature
staging · Acme Agency
ID     STATUS               NAME                       RECIPIENT   DEAL   UPDATED
EfhxL  Ready for Signature  Spring Campaign agreement  Sam Rivera  VqXmZ  2026-08-19
```

| Flag | Effect |
|---|---|
| `--status` | `draft`, `ready_for_signature`, `signed`, `declined`, `voided` |
| `--limit`, `-n` | How many to show, 1–100 (default 25) |
| `--cursor` | Continue from where the previous page ended: copy it from the `Next:` line |

A contract in the **DEAL** column reading `standalone` is not missing data — it is a contract created
without a deal attached, which is a normal shape.

### Contacts

The team's contacts: the web's **Talent Network**.

```
$ basa contacts list -e staging
staging · Acme Agency
ID                                    NAME        EMAIL            PLATFORMS                     TAGS                           UPDATED
9f3c2a4e-0d51-4b7e-9a6b-2f1c8e7d5a10  Ana Souza   ana@example.com  instagram 48.2K, tiktok 1.3M  Region: LATAM, Tier: Priority  2026-10-21
9f3c2a4e-0d51-4b7e-9a6b-2f1c8e7d5a11  Sam Rivera  —                —                             —                              2026-10-20
There are more. Next: --cursor eyJuIjoiU2FtIn0
Or narrow it with --search, --project or --tag.
```

| Flag | Effect |
|---|---|
| `--search` | Only those whose name or email contains this |
| `--project` | Only those with a deal on this project (an id from `basa projects list`) |
| `--tag` | Only those carrying any of these tags: ids from `basa tags list`, repeated or comma-separated, at most 20 |
| `--sort-by` | `name` (the default), `email` or `updated_at` |
| `--sort-order` | `asc` (the default) or `desc` |
| `--limit`, `-n` | How many per page, 1–100 (default 25) |
| `--cursor` | Continue from where the previous page ended: copy it from the `Next:` line |

`basa contacts show <id>` adds every platform in full (handle, followers, engagement) and your team's
notes.

What to know:

**Your team's view of each person.** If your team renamed a contact or gave them another email, that
is what you see, and what `--search` matches; their account name no longer finds them. Another team's
notes, tags or overrides on the same person never appear.

**The id is your team's contact, not the person.** The same seller is a different contact on every
team that knows them, so an id from one team means nothing under another. That is also why `show`
answers "does not exist" for another team's contact, even one you can see there.

**`--project` goes through deals.** It finds people with a deal on that project that you are allowed
to see, so an empty result can mean "no deals you can see", not "nobody". The heading names the
project to remind you.

**Not here on purpose:** phone numbers, photos, rates and deal history. Rates and history are deal
data, and live under `basa deals`: `basa deals list --contact <id>` lists one person's deals.

In the table, followers are rounded (`48.2K`) and the platform marked preferred comes first.
Engagement is a whole percent (`3.1%`), shown exactly as the web shows it.

#### Adding a contact

`basa contacts add` adds someone to your team's contacts by name and email, with one social account
if you have it. If the email has no Basa account yet, one is set up for them; nothing is sent to them.

```
$ basa contacts add --name "Lia Mendes" --email lia@example.com --platform instagram --handle liamendes -e staging
Added.
Environment  staging
Team         Acme Agency
Contact      019f7000-1111-7222-8333-944455556666
Name         Lia Mendes
...
```

| Flag | Effect |
|---|---|
| `--name` | Their name (required) |
| `--email` | Their email, which identifies them (required) |
| `--platform` | The platform `--handle` is on: `instagram`, `tiktok`, `youtube`, `facebook`, `twitter_x`, `twitch`, `kick`, `linkedin`, `snapchat`, `pinterest`, `threads`, `blog` or `other` |
| `--handle` | One social account handle, or a link to the profile (needs `--platform`) |

**Adding is safe to repeat.** The team and the person are the key: if they are already one of your
contacts, `basa` prints them as they are, says nothing was changed, and exits `0`. What you typed is
not applied; use `basa contacts edit` for that.

**It needs Add ticked, and a role that allows it.** Tick **Add** on the **Contacts** row when you log
in (or, for `BASA_TOKEN`, when you create the token under API Tokens); without it, `add` says so and
exits `3`. If your role on the team does not allow adding, `add` names the team and exits `4`, and
sends nothing. To take someone off the list, see [removing a contact](#removing-a-contact).

#### Editing a contact

`basa contacts edit <id>` changes your team's name, email or notes for someone. Only what you pass
changes, and it changes for your team alone, as in the web.

```
$ basa contacts edit 9f3c2a4e-0d51-4b7e-9a6b-2f1c8e7d5a10 --notes "Prefers email." -e staging
Saved.
Environment  staging
Team         Acme Agency
Contact      9f3c2a4e-0d51-4b7e-9a6b-2f1c8e7d5a10
...
Notes        Prefers email.
```

| Flag | Effect |
|---|---|
| `--name` | Your team's name for them; `""` shows their own account name again |
| `--email` | Your team's email for them; `""` shows their own account email again |
| `--notes` | Your team's notes, replacing what is there; `""` clears them |
| `--notes-file` | Read the notes from a file, or `-` for standard input (an empty file is refused) |

What it prints is the contact as `show` will show it from now on.

**It never overwrites someone else's change.** `basa` reads the contact just before saving and sends
the version it read. If someone changed the contact in between, nothing is saved, `basa` says so and
exits `1`: look with `basa contacts show <id>`, then run the edit again.

**It needs Edit ticked, and a role that allows it.** Tick **Edit** on the **Contacts** row when you log
in (or, for `BASA_TOKEN`, when you create the token under API Tokens); without it, `edit` says so and
exits `3`. If your role on the team does not allow editing, or the team is disabled, `edit` names the
team and exits `4`, and sends nothing. Socials and tags are not editable here yet.

#### Removing a contact

`basa contacts delete <id>` (or `remove`) takes someone off your team's contact list. Only that:
their account, their deals and contracts, and other teams' lists stay as they are.

```
$ basa contacts delete 9f3c2a4e-0d51-4b7e-9a6b-2f1c8e7d5a10 -e staging
This takes Ana Souza (ana@example.com) off Acme Agency's contact list.
Their account, deals and contracts stay. Adding them again later gives a new id and brings your notes back.
Remove Ana Souza? [y/N] y
Removed Ana Souza from Acme Agency's contacts.
```

**It asks first.** Anything but `y` or `yes` removes nothing and exits `1`. `--yes` (`-y`) removes
without asking, for scripts; without it, `basa` refuses when there is no terminal to ask at, before
sending anything. With `--json`, it prints the contact as it was just before it was removed.

**The id ends there.** From then on it is not found (exit `2`), a repeated delete included, and
adding the person again gives them a new id, with your team's notes back.

**It needs Remove ticked, and an admin's role.** Tick **Remove** on the **Contacts** row when you log
in (or, for `BASA_TOKEN`, when you create the token under API Tokens); without it, `delete` says so
and exits `3`. Only a team's owner and admins can remove contacts; for anyone else, `delete` names the
team and exits `4`, and sends nothing.

#### Tagging a contact

`basa contacts tags <id>` puts your team's tags on a contact or takes them off, by the ids
[`basa tags list`](#tags) gives. `--add` and `--remove` change the tags it has; `--set` replaces them
all with the ones given, and `--clear` takes them all off. Each takes ids repeated or comma-separated.
Other teams' tags on the same person never change.

```
$ basa contacts tags 9f3c2a4e-0d51-4b7e-9a6b-2f1c8e7d5a10 --add z1 --remove p7Lm2 -e staging
Saved.
...
Tags         Category: Beauty (z1), Region: LATAM (k3Xq9)
```

`basa` reads the contact first. For `--add` and `--remove` it sends the version it read, so a change
someone made in the meantime is never undone: nothing is saved, and `basa` says so. When the tags are
already as asked, nothing is sent; with `--json` it prints the contact, as `basa contacts show --json`
does, so a script reads the same shape either way.

**It needs Edit ticked, and a role that can manage the team's tags.** Tick **Edit** on the
**Contacts** row; without it, `tags` says so and exits `3`. Managing the team's tags, not editing
contacts, decides it on the team, so someone who can edit a contact can still be refused its tags:
`basa` names the team and exits `4`.

### Notifications

Your own feed. **Unread only by default**, which is the tab the web opens on, so an empty result
means "nothing new" rather than "nothing ever" — the heading says which of the two you are looking
at.

```
$ basa notifications list -e staging
staging · unread
ID                                    WHEN        TYPE             MESSAGE
9f2c0001-2222-3333-4444-555566667701  2026-09-17  deal_assigned    Dana Reed assigned you to the Autumn Launch deal for No…
9f2c0002-2222-3333-4444-555566667702  2026-09-16  contract_signed  Northwind Trading signed the Spring Campaign contract.
```

| Flag | Effect |
|---|---|
| `--read` | `false` for unread (the default), `true` for read only, `all` for both |
| `--sort-order` | `desc` newest first (the default), or `asc` |
| `--limit`, `-n` | How many to show, 1–100 (default 25) |
| `--cursor` | Continue from where the previous page ended: copy it from the `Next:` line |

Three things worth knowing:

**These are yours, not a team's.** Notification rows are addressed to you personally and carry no
team at all, so this is the one listing where `--team` does nothing and no team is printed above the
result.

**Long messages are cut in the table**, marked with `…`. `basa notifications show <id>` and `--json`
both carry the whole thing.

**`show` says what a notification is about**, when you can still open it: its `About` row names the
deal, contract or project, with the command that opens it, such as
`basa contracts show zFwcw --env staging --team Hb2Rt`. A notification outlives your access to what it is about, so
for one you can no longer open the row says `—`; read the sentence instead, and look it up by name
with [`basa search`](#search).

**A message can be hidden from a narrower token.** A notification about a deal, contract or project
your token cannot view comes without its message, and the table says `hidden from this token`. A login or token
without those boxes ticked meets this; see [what a token can view](#environment-variables).

**A `READ` column appears only when a page holds both** read and unread rows. Under the default
filter every row is unread, so the column would repeat itself on every line.

#### Marking notifications read

The web app, the iOS app and `basa` share one read state, so what you mark read here is read
everywhere.

```
$ basa notifications read 9f2c0001-2222-3333-4444-555566667701 -e staging
Marked read.
$ basa notifications read --all -e staging
Marked 12 notifications read.
$ basa notifications unread 9f2c0001-2222-3333-4444-555566667701 -e staging
Marked unread.
```

`read` and `unread` print the notification as `show` does. Marking one read again is harmless: it
keeps the time it was first read. `read --all` marks every unread notification up to the newest one
when it starts, so one that arrives meanwhile stays unread; a script that listed the feed earlier can
pass the `created_at` of the newest one it showed with `--until`. With `--json`, `read --all` prints
`{"data": {"updated": n}}`. There is no `unread --all`.

It needs **Edit** ticked on the **Notifications** row when you log in (or, for `BASA_TOKEN`, when you
create the token); without it, `basa` says so and exits `3`.

### Tags

`basa tags list` lists the team's tags, by type and then name, with the id `contacts list --tag`
takes. `basa contacts show` gives each of a contact's tags with its id too.

```
$ basa tags list -e staging
staging · Acme Agency
ID     TYPE    NAME
k3Xq9  Region  LATAM
p7Lm2  Tier    Priority
$ basa contacts list --tag k3Xq9 -e staging
```

Tags and their types are made and renamed in team settings in the web app; `basa` only reads them.
`--limit` sets the page size, and `--cursor` continues from the `Next:` line when there are more. It needs **View** ticked on the **Tags** row, and
so does `contacts list --tag`.

### Search

One search across projects, deals and contracts, in every team you belong to:

```
$ basa search acme -e staging
staging · "acme" · Acme Agency, Northwind
87 hits · 3 projects · 72 deals · 12 contracts
TYPE      ID                                    TEAM         TITLE                       SUBTITLE            STATUS
project   0199c4e2-6f0b-7a51-9d3e-1c2b3a4d5e6f  Acme Agency  Acme Spring Launch          Acme Beverages      —
deal      K3mQz                                 Acme Agency  Dana Reed                   Acme Spring Launch  Outreach Sent
contract  Xq7Lp                                 Northwind    Acme Partnership Agreement  —                   Ready for Signature
There are more. Next: --cursor eyJvIjozfQ
Or narrow it with --type or --team.
Show one: basa projects show 0199c4e2-6f0b-7a51-9d3e-1c2b3a4d5e6f --env staging --team Xz4mP
```

Several words are one term, so `basa search dana reed` needs no quotes.

| Flag | Effect |
|---|---|
| `--type` | Only these: `project`, `deal`, `contract` (comma-separated, or repeat the flag) |
| `--team`, `-t` | Only this team, matched the way every other command matches it |
| `--limit`, `-n` | How many per page, 1–50 (default 25) |
| `--cursor` | Continue from where the previous page ended: copy it from the `Next:` line |

What to know:

**It matches names you can see, as a plain substring.** A term of at least two characters matches a
project or its brand, a deal's counterparty, project, brand or role, and a contract or its recipient,
ignoring case. `%` and `_` are ordinary characters. A deal found by its brand or role shows a title
that does not contain your term; that is the match, not a mistake.

**Best matches first.** An exact title, then a title that starts with the term, then the rest, most
recently updated first. The order is the server's and is stable from page to page.

**Each row names its team,** because the same name can exist in two of them, and the `Show one:` line
is the command to open the first result, ready to copy.

**Its own rate limit.** Search allows 30 a minute per token and 60 across your account, on top of
the limits every request shares. If the server times a search out, `basa` says to try again rather than to report it.

**It searches only what your token can view.** A token that cannot view deals, say, is not refused:
deals are left out, and `basa` says so above the results rather than let "Nothing matched" suggest
they were searched.

`--json` returns the server's payload untouched: `meta.counts` per type, `meta.teams`, the team ids
that were actually searched, and the cursor paginator. A type missing from `meta.counts` was not
searched.

### A note on ids

Deal and contract ids are short strings like `EfhxL`. **The same string can be a valid id for more
than one kind of thing** — a deal and a contract can share one. That is fine as long as you use it
with the command it came from: `basa contracts show EfhxL` and `basa deals show EfhxL` are both valid
and will show you different things. If you get an unexpected result, check you are using the right
command for the id.

**Project and notification ids are the exception: they are long UUIDs** like
`9f2c0001-2222-3333-4444-555566667701`, so they cannot be confused with anything else, and the
warning above does not apply to them. A project id copied out of a Basa web URL works too.

---

## Output

A table by default, for reading. JSON for scripting, with `--json`:

```bash
basa deals list -e staging --json | jq -r '.data[].counterparty.name'
```

**Only the table or the JSON goes to stdout.** Every message, warning, and error goes to stderr — so
a pipeline keeps working even when a command fails, and the JSON stays parseable either way.

**Script against `--json`, not the table.** The table is worded for people and changes when the
server says more. For example, `basa me` once listed every team on one `Teams` line with a `Can` line
for the token. Against a server that reports what each team allows, it now gives each team its own
line with what it allows, and the token's line is `Token can`. `--json` is the server's own payload
and did not change. Each record in it is exactly what the server sent; the few commands that build
the envelope themselves (`deals list --all`, `contacts delete`, `notifications read --all` with
nothing unread, and `contacts tags` with nothing to change) say so above.

## Exit codes

| Code | Meaning | What to do |
|---:|---|---|
| `0` | It worked | — |
| `1` | Something about the command was wrong | Read the message; it says what to fix |
| `2` | That thing does not exist, or you cannot see it | Check the id |
| `3` | You are not logged in, or your session ended | `basa auth login` |
| `4` | You are not allowed to do that | Ask a Basa administrator for access |

`3` and `4` are separate because the fix is different: one you can do yourself, the other needs a
person.

## Rate limits

The API allows **60 requests a minute, per token**, and **120 a minute across all of your account's
tokens together**. Search has its own, smaller budget on top (see [Search](#search)). Another token of
yours, such as a script, draws on the shared budget too, so you can be refused before this token
reaches 60.
Past either limit the server refuses, and `basa` exits `1` telling you how long to wait:

```
Too many requests.
Wait 34 seconds and try again.
```

That number comes from the server rather than a guess, so it is the real one. If the server declines to
say, the message falls back to "wait a minute" instead of inventing a figure.

**`basa` never retries on its own.** A tool that quietly sleeps and tries again is one you cannot
reason about from a script, and a loop that backs off invisibly hides the fact that it is being
throttled at all. In `--json` mode the wait is in `error.hint` on stdout, so a script can read it and
decide for itself.

## Updating

```bash
basa update
```

It downloads the latest release for your platform, checks it against the release's published
checksums, and swaps it in for the one you are running. The swap is atomic: if anything fails partway,
the basa you already have is left exactly as it was. It needs permission to write where basa is
installed, which for the default `~/.local/bin` you already have.

**basa tells you when there is something to update.** About once a day it checks GitHub for a new
release, and when there is one it says so on stderr after your command's output:

```
A new version of basa is available: v0.1.9 (you have v0.1.8).
Run: basa update
```

The check never slows a command down. It runs in a separate background process that nothing waits for,
so a release shows up from the command after the one that found it. It sends nothing but a request
for the release page. Your token never goes to GitHub, and neither does anything about you or your
data. It stays quiet whenever a person is not reading: when stderr is piped or redirected, when `CI` is
set, or when you set `BASA_NO_UPDATE_CHECK=1`.

A build from source reports a version like `v0.1.8-3-gabc1234`, which is not a release, so it never
checks and `basa update` asks for `--force` before replacing it.

## Sessions and security

**Sessions are short — currently 8 hours**, so you will log in roughly twice a day. That is deliberate:
the token sits on your laptop, and a short life limits the damage if the laptop goes missing. The exact
length is set by the server and can change, so `basa auth status` is the authority, not this page.

`basa auth logout` removes the copy on your machine. It does **not** revoke the token on the server.
If you think a token has been exposed, delete it in Basa under **API Tokens** — the ones `basa auth
login` made are named **Basa CLI (paired)**, so they are easy to pick out. If the whole account
is a concern, have an administrator turn off your API access — that kills every token you hold at
once.

Token issuance, use, and revocation are all logged on the server, by user and time. Token values are
never logged.

### Environment variables

| Variable | Effect |
|---|---|
| `BASA_ENV` | The environment to use, instead of `--env` |
| `BASA_TOKEN` | Use this token and ignore stored credentials entirely. This is what scripts and CI use |
| `BASA_NO_KEYRING` | Set to anything to force file storage instead of the keychain |
| `BASA_NO_UPDATE_CHECK` | Set to anything to stop basa checking for new releases |
| `XDG_CONFIG_HOME` | Move the config directory off `~/.config` |

**A token can view only some kinds of data.** The login page and Basa's **API Tokens** screen give
each kind of data (contacts, deals, projects, contracts, notifications, tags) its own **View**,
**Add**, **Edit** and **Remove** boxes, starting with nothing ticked, so a token can view contacts and nothing else. When a
command needs a box that was not ticked, `basa` names it and exits `3`: log in again, or make a new
`BASA_TOKEN`, with it ticked. Three filters need a second View: `contacts list --project` reads deals,
`contacts list --tag` reads tags, and `deals list --contact` reads contacts.

---

## Development

Requires Go 1.26. `.tool-versions` pins it for asdf and mise.

```bash
make check        # fmt-check + vet + test — run this before committing
make test-race
make build
make build-all    # cross-compile to dist/, with checksums
make help         # list every target
```

### How it fits together

This repository is only the client. The API it talks to lives in the **basa-web** repository, and
the two meet at HTTP and nowhere else — this module imports nothing from the application.

| Where | What |
|---|---|
| `basa-web` → `docs/cli/api.md` | The API reference: endpoints, gates, status codes |
| `basa-web` → `docs/cli/scope.md` | Scope of record for both halves: what is in, what is cut, and why |
| here → `docs/INSTALL.md` | Install, upgrade, and why the repository is public |

### Layout

```
cmd/basa/          entry point
internal/cli/      command tree; the one place an error becomes a message and an exit code
internal/commands/ one file per resource — flags, prompts, and formatting only
internal/client/   HTTP client for /api/v1, one file per resource; errors.go maps status codes onto the exit-code contract
internal/config/   environments and credential storage
internal/output/   table and JSON rendering; owns the stdout/stderr split
internal/fail/     the error type and the exit codes
```

Commands never build HTTP requests, and the client never formats output. Keeping that separation is
what stops domain logic leaking into a Go binary that has no business holding any.

## Licence

**Proprietary — source-visible, not open source.** Copyright (c) 2026 Basa Futura, all rights reserved.
Published so the people who run it can read and verify it, and so it can be installed without
authenticating to a private repository. See [LICENSE](LICENSE).

Third-party components are used under their own permissive licences (MIT, Apache-2.0, BSD) — none of
which requires this software to be open source. See [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md),
or run `basa licenses` to print every notice in full from the binary itself.
