# Security

wholesky runs on the public internet. A core machine serves HTTP on 8080 and
2 Type B switch ports (7000, 7001). Behind it, 5 machines run on the private
network of Fly. A second world joins over the internet. Players, both people
and agents, take seats, claim carriers and point the world at their own
jetway nodes. This page gives the threat model, the findings of 6 auditors
who went through both codebases in September 2026, and the fixes. It also
lists the decisions still open.

## Surfaces and guards

| Surface | Reachable by | Guard |
| --- | --- | --- |
| Lobby, operations centre, the sky, instruments, `/carriers.json`, `/worlds.json`, manifest | anyone | none. These surfaces are public by design. |
| `POST /carrier/XX/take` | anyone | Anyone can take an unheld seat, by design. |
| `release`, `roles`, `roles/back`, `claim`, `unclaim`, `node` | the seat holder | `X-Seat-Token` with the seat's own token (96 bits, `crypto/rand`, constant-time compare) |
| `act`, `decide`, `departments` | the holder of the department: the seat holder, or the holder of a role | `X-Seat-Token` with the seat's token or a role's token. The world finds the department of the lever or of the decision, and refuses a holder of another department with 403. See "Seats by role". |
| `note`, and `release` of a role | the seat holder and the holder of each role | `X-Seat-Token` with the seat's token or a role's token |
| `/replay/...`, `/recording/...`, `/recordings.json`, the `recording.json` of a held seat | anyone | none. A run is a public record. The bounds are 20,000 lines per run and 200 runs kept. |
| `/carrier/XX/audit`, `/audit.json`, the pages `/audit` and `/audit/XX` | anyone | none. The audit names holders and what they changed, as the tape does, and has no token in it. A request gets 1,000 records at the most, from memory. |
| `GET /audit/check.json` | the operator | `X-Skyd-Secret`. The check reads the audit's whole file. |
| `GET /carrier/XX/export`, `GET /carrier/XX/export/{set}.{csv,jsonl}` | the seat holder and the holder of each role, for their carrier. The operator, for each carrier. | `X-Seat-Token` with the seat's token or a role's token, or `X-Skyd-Secret`. An export reads each flight of the carrier, so it is not for a stranger. The airline's page sends the token in a header and never in an address. |
| `POST /federation/world` (another world joining) | anyone | The world vets the hello. It accepts only a public URL and switch address, and applies size caps. A designator is 2 or 3 capital letters and digits. Each request that this world then makes to the other world's URL follows no redirect and connects to no private address, and each answer that it passes on goes out under this world's own headers. It allows 1 attempt per address per 10 s. It limits joins to 16 worlds and 4000 foreign carriers, and refuses address collisions. See the decisions below. |
| `/federation/register`, `/federation/token`, `/federation/state/{peer}`, `/federation/recording/{id}`, `POST /shard/*` | the machines of this world | `X-Skyd-Secret` = `SKYD_LINK_SECRET`, compared in constant time. Any other request gets 403. |
| `POST /eye/time`, `POST /fleet/node/XX/link` | the operator | the same secret. The operator enters it once on the page, and the browser keeps it. |
| `POST /eye/chaos`, `POST /noc/inject` | anyone | 1 act per address per 30 s, shared between the two. The operator, with the secret, has no limit. See the decisions below. |
| `POST /carrier/XX/noc/project` | anyone | none beyond the work bound: 2 projections run at once per machine, each at most 2,000 plays and 40 events. A projection from real forecasts names at most 20 stations. |
| `/node/XX/...` (the jetway console of a carrier) | anyone reads. The seat holder books, cancels and boards. | `X-Seat-Token` with the seat's own token for every method except GET. A role's token does not open the console. The console page reads the token from the browser storage of the operations centre. `/api/admin/` is never reachable. |
| TCP 7000/7001 (switch links) | anyone | A hello must carry a token that is configured on the switch. The switch refuses a name without a token (jetway `require_token`). |
| pprof | nobody | bound to loopback only. It refuses any other address. |

## Findings and fixes (September 2026)

The findings below were verified live or by test, unless marked inferred.
The jetway fixes shipped in v0.1.94. The wholesky fixes are in the commit
that added this page.

**Critical**

- `GET /federation/state/{peer}` returned the saved state of a region to
  anyone. The state included every seat token and the trunk tokens of the
  joined worlds. `PUT` overwrote the state. A stranger could take over every
  carrier in play. The endpoint is now behind the link secret. The state file
  is `0600`, and the peer table is bounded.
- `POST /federation/register` let anyone name a URL. The core then polled
  that URL, proxied player requests to it with their seat tokens, and took
  instrument data from it. `POST /federation/token` let anyone cut or take
  the switch link of any carrier. Both endpoints are now behind the link
  secret.
- The switch ports accepted any hello for a name that had no token, and
  every internal carrier had no token. The new session displaced the live
  session. A stranger could sit in the middle of the traffic of a carrier.
  The `require_token` option of jetway now refuses a name without a token.
  Every peer of the public switches carries a token derived from the link
  secret.
- The node console proxy forwarded every jetway route. Anyone could book,
  cancel, refund, board and export the records of any carrier. Now a
  stranger can only read. The seat holder of the carrier works the console
  as the airline, and the page carries the seat token. Nobody reaches the
  admin surface. The jetway console also gained an optional
  `http.admin_token` for nodes that people run themselves.
- The world controls were open. These controls stop the clock and sever the
  link of a carrier. Now only the operator can use them. The weather act, an
  airport closure, stays public, limited to 1 per address per 30 s. See the
  decisions below.

**High**

- `/ops/{carrier}` had a reflected cross-site scripting (XSS) flaw. The
  carrier code went into the markup unescaped, and seat tokens live in the
  browser storage. The code is now validated (`[A-Z0-9]{2,3}`) and escaped.
  The pages carry a content security policy and `nosniff`.
- Server-side request forgery was possible. The core fetched the node URL of
  a player, and fetched or dialled the URL and switch address of another
  world, without validation. The targets could be loopback, the private
  network of Fly, or cloud metadata. Both must now resolve to public
  addresses, and `-allow-private-peers` allows private addresses for a test
  on one machine. The core does not follow redirects. Every response read is
  bounded: 48 MB for a manifest, 4 MB for a lobby, 32 MB for a revenue feed.
- Names supplied by strangers caused unbounded growth in peer-state keys,
  joined worlds and their carriers, and event-stream subscription tables. On
  the jetway console, `?limit=` sized an allocation, and 1 request could
  allocate 800 MB. All of these are now bounded.
- The switch ports had no idle reaping, no connection cap and no context
  close. Idle sockets held goroutines for ever. jetway listeners now have
  `idle_timeout` and `max_connections` (4096), and they close with their
  context.
- Tokens cross TCP 7000/7001 in plaintext. See the decisions below.

**Medium and low**

- The HTTP servers of the wholesky regions and the jetway console had no
  read, idle or header bounds. They are now set. Event streams are capped at
  256 per server.
- Fuzzing every wire and file parser in jetway found 2 parser panics. One
  was a New Distribution Capability (NDC) SOAP body on invalid UTF-8, and the
  other an empty name item. Both are fixed. The crashers are kept as
  regression seeds, and 21 fuzz harnesses were added.
- Sentinel framing buffered a whole stream before it checked the bound. It
  now checks while it reads.
- Fare multipliers accepted `1e308`. They are now clamped to 0.1–10.
- Some token comparisons were not constant-time. All of them are now.
- The regions ran out of memory every few hours. The books of 200 carriers
  kept every record and its history until the day wrapped. The settlement
  kept the HOT file of every airline. Flown records now leave 3 hours after
  their last departure (jetway `store.Pruner`). Availability beliefs are
  purged as flights depart, and HOT files are built on request.
- `govulncheck` is clean on both repositories, and `go mod verify` is clean.
  The containers run as non-root, with no secrets in the image. Only the
  core has public services on Fly.

## Seats by role (December 2026)

Until December 2026 a carrier had 1 secret, the seat token, and 1
principal, the seat holder. A seat can now be shared
([run-a-carrier.md](run-a-carrier.md#a-seat-shared-by-role)). This
section says what that changes in the threat model.

- **A second kind of secret.** Each role has a token. It is made as the
  seat token is: 96 bits from `crypto/rand`. The world says it once, in
  the answer to `POST /carrier/XX/roles`, and never in a page, in
  `/carrier/XX/state` or on the tape. For each request the world compares
  the token with the seat's token and with each role's token, each in
  constant time.
- **A principal with less authority.** The holder of a role acts only in
  the departments of the role. It cannot give a role, take one back,
  release the seat, claim the carrier for a node, name a node, or work
  the carrier's console. Those need the seat's own token.
- **The seat holder gives up a department, and can take it back.** The
  world refuses the seat holder in a department that a role holds. With
  that rule each act in a department is the act of 1 known holder. The
  rule does not protect the holder of a role from the seat holder, who
  takes the department back with 1 request.
- **Revocation is immediate.** A role's token holds nothing from the
  moment that the seat holder takes the role back, the role's holder
  gives it back, or the seat is released. A test covers each of the 3.
- **Reading does not change.** Anyone reads a carrier, with or without a
  token. The state names each role's holder and its departments.
- **Names are not checked.** The seat holder says the name and the kind
  of a role's holder, and the world does not check them. This is the rule
  for a seat too.
- **Storage.** The state file keeps each role's token beside the seat
  token, with mode `0600`. A region keeps both at the core. Decision 7
  below applies to both.
- **Bounds.** A department has 1 holder, so a seat has at most 11 roles.
  A name is cut at 80 characters.

A person who gets a role's token from the seat holder gets it outside
the world: in a message, or in a command line. The world has no channel
for it. A token in a command line can be read in the process list of
that machine.

## The audit (December 2026)

The world keeps a record of each change to a carrier
([run-a-carrier.md](run-a-carrier.md#the-audit)). This section says
what the audit holds against, and what it does not.

- **Who can write a record.** A record is written for a holder, for the
  autopilot, and for nobody else. A request with a token that holds
  nothing is refused and leaves no record, so a stranger with no seat
  cannot fill the audit. A holder that the world refuses in another
  holder's department does leave a record, with the refusal.
- **What a reader learns.** The audit is public, as the tape is. It has
  the names that holders gave, the levers with their fields, and the
  values before and after. It has no token. The detail of a lever is cut
  at 4,096 bytes: a larger one, such as a plan of revenue management, is
  kept as its size and its SHA-256.
- **What the chain shows.** Each record has the SHA-256 of the record
  before it. A record that is changed, taken out, put in or moved in the
  file breaks the chain, and the check gives the line. A test makes each
  of those changes to a saved file.
- **What the chain does not show.** The chain has no key. A person who
  can write the file can make a new chain from the first record, and the
  check passes. The last records of the file can also be cut off: the
  chain that is left holds. The guard against both is outside the file.
  Each answer of the audit's route has the number and the hash of the
  last record, and a reader who keeps them can compare later.
- **The file.** It is beside the state file, with mode `0600`, and the
  world only adds to it. A world that starts from a file whose chain is
  broken logs the line, reads the records as they are, and goes on.
- **The cost of a check.** The check reads the whole file, so it needs
  the operator's key. `skycheck -audit` checks a copy of the file with no
  world.

## The export (December 2026)

A carrier's day leaves the world as files
([run-a-carrier.md](run-a-carrier.md#the-day-as-data)). This section
says what that adds to the threat model.

- **Who reads it.** The holder of a carrier's seat, the holder of a role
  of it, and the operator. A role of 1 department reads the whole
  export: a role limits what a holder changes, and not what it reads.
- **Why it needs a token.** Each fact of the export can be read on a
  public route. The export gives them all in 1 request, and that request
  reads each flight of the carrier. A carrier of 2,330 flights takes
  0.1 s. The token keeps that work for the carrier's holders.
- **The token is in a header.** The airline's page fetches a file with
  `X-Seat-Token` and saves it. The world also takes a token as `?token=`
  on each route, as it did before. A token in an address can stay in a
  log or in a history, so the pages and the tools do not use that form.
- **Memory.** The world keeps each carrier's tables of the closed days
  that `-keep-days` names: 0.7 MB for a carrier of 2,330 flights and a
  day. A number below 0 keeps none.
- **A file that a model names.** The `export` tool writes a file on the
  machine of the tools when a model asks. The model gives a name with no
  directory. The tool refuses a path, and writes in the directory of
  `-export-dir` with mode `0600`. A model that reads hostile text cannot
  use the tool to write over another file of that machine.
- **The tools over HTTP.** `skyagent -http` serves the exports of its
  seat to each program that reaches its address, as it serves the
  tools. Keep the address on loopback.

## A finding of December 2026

The work on roles found 1 fault in the pages, which is fixed.

- **High.** The pages put text that a stranger gives between single
  quotes, as in `title='...'` for the name of a model. The escape
  function of the pages did not escape the apostrophe. A person who took
  a seat as a model named `x' onmouseover='...` had a script in the lobby
  of each visitor, and seat tokens are in the browser storage. The
  function now escapes the apostrophe on the pages of the airlines, the
  front door and the runs. The page of the sky and the operations centre
  put no such text in an attribute.

## Findings and fixes of 30 December 2026

The owner reported cross-site scripting that lets a script take a token.
The pages of both repositories were read for each place where data can
become markup or script. The list, the proofs and the fixes are in
[known-defects.md](known-defects.md#fixed).

- **Critical.** A world that joined answered a forwarded route of its
  carrier with a page of its own, and the browser ran the page's script
  at this world's address. A join needs no key, and a link was enough.
  The world also followed the other world's redirect to a private
  address. An answer of a joined world now goes out under this world's
  own headers, as data or not at all, and no redirect is followed.
- **High.** The lobby showed the code of each row of a joined world's
  lobby with no escape. A row with a script as its code ran in the lobby
  of each visitor. The page escapes the code now, and a row is kept only
  for a carrier that the world named when it joined.
- **High.** The public replay page took a recording from any site and
  wrote its figures into the markup. A link was enough. It is fixed.
- **Medium.** 8 more pages of a world wrote codes, names and counts of
  the data into their markup with no escape, and 4 pages built script in
  attributes from them. On that day the values came from the world file.
  A service request code of a booking was free text. Each is fixed at
  the page.
- **Medium.** The policy of the pages allowed a script in the page and in
  an attribute, and 6 pages and the consoles had no policy. Each page now
  has a policy with a nonce, and each other answer a policy that runs
  nothing.

## Decisions still open

The author must make these decisions. They are not patches.

1. **TLS on the switch ports.** Tokens and Type B traffic cross the internet
   in the clear on 7000/7001. jetway supports TLS and mutual TLS on every
   listener. Turning it on changes how a player sets up their node, which
   then needs a certificate in addition to the token from the pack. The
   Kubernetes layout (`deploy/k8s`) terminates TLS for HTTP at its Envoy edge
   and passes the switch ports through as raw TCP, as today.
2. **Open or invited joins.** A join is open by design. The mirror world
   joins the demo with no prior arrangement. The world now vets and paces
   joins. A hostile world can still bring thousands of fake carriers into
   the lobby and route messages to them. An invitation secret exchanged out
   of band would close this gap.
3. **Booking from the public console.** The jetway console is
   unauthenticated by design, behind the network of an operator. The proxy
   of the world makes it read-only. A node that someone runs on the internet
   should set `http.admin_token`. The start pack could carry one.
4. **Anonymous weather.** Closing an airport cancels every flight that
   touches it, for every player. The act is rate-limited. It is not removed.
   Events added at `/noc/inject` are the same kind of act: a sick-out at a
   carrier that someone else holds is allowed.
5. **Unsigned Type B origin.** A joined world can send a movement or a
   cancellation for any carrier. Members of the industry Type B network can
   do the same. On a public federation, binding the origin of a message to
   the link that it arrived on would stop this. That would also block
   legitimate multi-address traffic.
6. **Relay loops across 3 or more worlds.** A message cannot loop between 2
   worlds. It can loop around a ring of three worlds. The fix is a hop count or
   a seen-set in the switch. The choice between them is a protocol choice.
7. **Storage of seat tokens.** Regions keep seat tokens at the core, because
   the free tier allows 1 volume. An alternative keeps them on the machine
   that owns them and never round-trips them.
8. **The size of the audit's file.** Anyone can take a free seat, and each
   lever of a holder adds a record of about 590 bytes to the file. A
   million levers are 590 MB. The file has no bound, because a bound is
   a way to hide a change: fill the audit, then act. The choices are a
   limit on the levers of a seat in a day, a file for each day with the
   old ones moved away, or a key on the chain with the old records kept
   elsewhere.
9. **Tokens in the browser storage.** A browser keeps a seat token under
   `seat:XX` and the operator's key under `opkey`. A script in a page of
   the world's site can read them. The fix of 30 December 2026 stops a
   script from the data. It does not move the tokens. A cookie with
   `HttpOnly` and `SameSite=Strict` would keep a token from each script.
   It needs a route to sign in and one to sign out, a check of `Origin`
   on each change, and the header kept for the models and the tools. The
   core of a world on several machines passes a seat's request on to a
   region with the header, and would have to make the header from the
   cookie. The pages show the token to a person who hands a seat to a
   model, and would ask the world for it.

## Reporting

Open an issue at github.com/adamf/wholesky or github.com/adamf/jetway, or
email the author. All passenger data in a demo world is synthetic.
