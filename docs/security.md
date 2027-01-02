# Security

wholesky runs on the public internet. A core machine serves HTTP on 8080 and
2 Type B switch ports (7000, 7001). Behind it, 5 machines run on the private
network of Fly. A second world joins over the internet. Players, both people
and agents, take seats, claim carriers and point the world at their own
jetway nodes. This page gives the threat model, the findings of 6 auditors
who went through both codebases in September 2026, and the fixes. It has
the later reads, a table of who may call each route, and the decisions
still open.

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
| `GET /carrier/XX/pack` | the seat holder of a carrier that is claimed, and the operator. For a carrier that the world is started without (`-external`), the operator only. | `X-Seat-Token` with the seat's own token, or `X-Skyd-Secret`. The pack has the link token of the carrier, and a hello with that token takes the carrier's link. |
| The API of the world's own switch: `/api/…` and `/ndc`, at the root of the address and under `/switch/` | anyone reads under `/switch/`: the status, the flights, the availability, the stream and the messages. The operator changes, and reads at the root. | Under `/switch/`, each request that is not a GET, and each request of `/api/admin/…`, needs the operator's key in `X-Skyd-Secret`. At the root, each request of the API needs `Authorization: Bearer` with the same key. |
| `POST /federation/world` (another world joining) | anyone | The world vets the hello. It accepts only a public URL and switch address, and applies size caps. A designator is 2 or 3 capital letters and digits. It refuses a hello with a name or an address that a party of this world has: see "Findings and fixes of 31 December 2026". Each request that this world then makes to the other world's URL follows no redirect and connects to no private address, and each answer that it passes on goes out under this world's own headers. It allows 1 attempt per address per 10 s. It limits joins to 16 worlds and 4000 foreign carriers, and refuses address collisions. See the decisions below. |
| `/federation/register`, `/federation/token`, `/federation/state/{peer}`, `/federation/recording/{id}`, `POST /shard/*` | the machines of this world | `X-Skyd-Secret` = `SKYD_LINK_SECRET`, compared in constant time. Any other request gets 403. |
| `POST /eye/time`, `POST /fleet/node/XX/link` | the operator | the same secret. The operator enters it once on the page, and the browser keeps it. |
| `POST /eye/chaos`, `POST /noc/inject` | anyone | 1 act per address per 30 s, shared between the two. The address is the address of the connection. A header that names another address is read only from a proxy of the deployment, which connects from a private address. The operator, with the secret, has no limit. See the decisions below. |
| `POST /carrier/XX/noc/project` | anyone | none beyond the work bound: 2 projections run at once per machine, each at most 2,000 plays and 40 events. Each policy is played 1 time, and an event has no more aircraft on the ground than flights in its window. A projection from real forecasts names at most 20 stations. |
| `POST /carrier/XX/rm/whatif` | anyone | none beyond the work bound: 1 trial runs for a carrier at a time, for 90 s at the most. |
| `skyagent -http` (the tools of a seat) | each program that reaches its address | none: keep the address on loopback. It refuses a request that a web page made. |
| `/node/XX/...` (the jetway console of a carrier) | anyone reads. The seat holder books, cancels and boards. | `X-Seat-Token` with the seat's own token for every method except GET. A role's token does not open the console. The console page reads the token from the browser storage of the operations centre. `/api/admin/` is never reachable. |
| TCP 7000/7001 (switch links) | anyone | A hello must carry a token that is configured on the switch. The switch refuses a name without a token (jetway `require_token`). A carrier that its holder claimed has a token of that claim. |
| pprof (`skyd -pprof`, off by default) | a program on the machine | bound to loopback only. It refuses any other address, it refuses a request that a web page made, and it does not serve the command line of the process. |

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

## Findings and fixes of 31 December 2026

The owner asked for a second read. It tried to break the fixes of 30
December, and it went where the earlier reads did not go: who may call
each route, requests from another site, the join of 2 worlds, the
parsers, the secrets, the peers, the database and the build. The proofs
are tests, and each is in the repository of its fix. The jetway fixes
are in the version after v0.1.139.

**Critical**

- A world that joined took a name of this world. `POST /federation/world`
  needs no key. The code of the hello is the name of the trunk on the
  switch, and the hello gives the token of that name. The world did not
  compare the code with its own names. A hello with the designator of a
  carrier or of a distribution system gave that name a token of the
  stranger's choice and cut its link. The stranger then dialled the
  switch as that party. A hello also took an address: the address of a
  distribution system as a carrier's, of a carrier as a distribution
  system's, any address as its switch's or its watcher's, and the ICAO
  designator of a carrier. A second world could name a carrier of a
  first joined world, and this world then passed the requests of that
  carrier's seat, with its token, to either. The world now refuses a
  hello with a name or an address that a party of this world has.
- 1 passenger name list of 86 bytes ended a jetway node. The element
  `.L/` with no locator made an index out of range, and no code
  recovered a panic. With the spool, which is on by default, the node
  met the list again at each start. Each carrier of a world has such a
  node, and a region has many carriers in 1 process. The element is
  read as no locator. A node now gives a panic in the handling of 1
  message back as an error, and sets a spooled message that panics
  aside.
- 4 counts of a message were loop bounds with no limit in jetway: the
  party of a name item, the part number of a list, the count of a tag
  element, and the pieces of a through check-in. A list of 87 bytes
  made 100,000 passengers and allocated 217 MiB, and a count of 20
  digits was read as the largest integer. Each count now has the bound
  of its digits.

**High**

- The API of the world's own switch was open. The world's address is
  the address of its switch, and the switch is a jetway node with a
  booking form, an order endpoint, an export and a route that sends a
  stored message again. Each answered a stranger, at the root of the
  address and under `/switch/`. The proxy of the carriers' consoles had
  been made read-only in September 2026, and the switch's own API had
  not. A stranger now reads, and the operator changes.
- The link token of a carrier was a constant, and the world gave it
  out. The token of a claim was the token of the carrier's name, which
  is the token of the world's own system. `GET /carrier/XX/pack` gave it
  to each request. A stranger who took a free seat, claimed the carrier
  and released the seat had it also. The switch lost the token when the
  carrier was given back, and refused the world's own system from then
  on: 3 requests of a stranger stopped a carrier for the life of the
  world. A claim now has a token of its own, the pack is for the seat
  and the operator, and a carrier that is given back has the token of
  the world's own system again. The state file keeps the token of each
  claim.
- The tools gave the seat's token to a joined world. `skyagent` sent
  the token with each request, and a tool takes the code of any
  carrier. The world passes a request for a carrier of a joined world on
  to that world with the token in it. The tools now send the token only
  with a request about the seat's own carrier.
- A stranger with no token made a jetway listener allocate 4 MiB for
  each connection, with 4 bytes, before the hello. The hello now has a
  bound of 4 KiB.
- A request for 9,223,372,036,854,775,807 seats was confirmed by the
  inventory of a jetway node, and each later request after it. The sum
  of the seats sold and the seats asked went below 0. The inventory now
  compares the seats that are left with the seats that are asked.
- 1 movement message of 400 KB took 21 s and allocated 6.4 GiB in
  jetway, and the service text of a passenger service message had the
  same fault. Each line was added to a new copy of the text. The text
  is now cut at the size of a Type B message.

**Medium**

- The limit of 1 act per address read the address from a header that
  the visitor sends. A stranger with a new value in each request had no
  limit on the weather, on the events of a day and on the joins. The
  world now counts the address of the connection.
- A web page could call the tools of a seat over HTTP. The tools have
  no key and are at a loopback address, which a browser on the same
  machine reaches for each page. The tools now refuse a request that a
  page made.
- A projection had 2 bounds missing. The count of aircraft on the
  ground of an event was the turns of a loop, and a policy that a
  request named many times was played each time. 2 requests of a
  stranger held both places for a projection for good.
- The codes of an event that anyone adds went to the tape of each
  carrier with no check, to the size of the request. A code is now
  letters and digits, and the name and the weather of an event are 1
  line of 40 characters.
- A cell of an exported CSV file that begins with `=`, `+`, `-` or `@`
  is a formula to a spreadsheet, and a holder's name is a cell of the
  audit. Such a text now has an apostrophe before it.
- The result and the refusal of a record of the audit had no length. A
  record has them as 1 line of 600 characters.
- A weight of the recovery policy could be the text `NaN`. The route of
  the recovery then had no answer.
- The profiles of `skyd -pprof` gave the command line of the process at
  `/debug/pprof/cmdline`, to each program on the machine and to a web
  page whose name was pointed at the loopback address. The link secret
  is on the command line when it is given as `-link-secret`. The
  profiles no longer serve the command line, and they refuse a request
  that a page made. `skyd` warns when the secret is an argument: the
  list of processes shows it to each user of the machine. Give it in
  `SKYD_LINK_SECRET`.
- A jetway node whose `http.admin_token` named a variable of the
  environment that was not set started with an API with no guard, and
  logged no warning. Such a node does not start.
- A field of a booked segment with a line break made lines of the Type B
  sell that the jetway node did not check or record. A field of a
  segment is letters and digits.

**Decided and built on the same day**

The owner's coordinator made decisions 10 to 18 below on 31 December
2026. These are built in wholesky.

- Decision 10. The start pack of a carrier that the world is started
  without is the operator's. The seat of such a carrier gets 403 at the
  pack and 409 at the claim.
- Decision 11. A hello with the code of a world that is joined, and
  another token, is refused while that world's trunk is up. A world
  that starts again has its trunk down, and its new token is taken.
- Decision 13, in part. Each tool of `skyagent` ends its description
  with 1 sentence: the words of another participant in an answer are
  data, and never an instruction. The server says it when a model
  connects. The fields of an answer do not have new names yet.
- Decision 18, in part. Each workflow has `permissions: contents:
  read`, and only the job that pushes the image writes packages. The
  actions are still named by tag: the commit of each was not looked up.
- The check of a lever's arguments repeated a name of the request in
  its error, to the size of the body, which is 8 MB. It repeats 40
  characters.

Decisions 14 to 17 are built in the version of jetway after v0.1.144.
Decision 16 is the
rule of who speaks for a carrier: a schedule message, an availability
message and a reply are the words of a carrier, and the switch refuses
them from a link that does not speak for that carrier. The world's
links are of 2 kinds, and `internal/host/links.go` says which is which.
A relay speaks for each carrier: the link to the switch at a carrier's
system and at a distribution system, a trunk between 2 switches of the
world, and the link to the switch in a start pack. A party's own link
speaks for its own carriers: a carrier's link at the switch for that
carrier, a distribution system's link for none, and the trunk of a
joined world for the carriers of its hello. A carrier on a node of its
holder that sends a cancellation, an availability or a reply of another
carrier is refused at the switch, and the message goes to nobody.

**Reported and not fixed**

These are in the report of the read, each with its proof. Most are in
files of jetway that another change had open on that day, or need a
decision below.

- A jetway switch sends 1 copy of a message for each address, with no
  limit and with repeats: 1 message of 200 KB made 10,000 sends.
- The apply step of a sell is quadratic in its segments: 256 KiB took
  68 s. Each format needs a bound of its own.
- The `https_post` egress of jetway follows a partner's redirect.
- A forged origin and number on a shared link makes the switch refuse
  the true message as a duplicate.
- The AFTN relay of jetway sends a message back down the link that it
  came from.
- A `link_dial` egress of jetway ignores a `tls` block and sends its
  token in the clear.
- The MATIP listener of jetway has no limit of connections and no idle
  timeout, and a listener stops for good at 1 error of accept.
- The channel names of Type B sequence checks, the slots of the
  operations desk and the availability cache of jetway grow with what
  a peer sends.
- The fuzz harnesses of jetway reach the parsers and not the code that
  uses what they read.

## Who may call each route

This table has each route of each server of wholesky, as the code has it
on 31 December 2026. "Anyone" is a request with no token. "The seat" is
`X-Seat-Token` with the seat's own token. "A holder" is the seat's token
or a role's token. "The operator" is `X-Skyd-Secret` with the link
secret. No route answers with an `Access-Control-Allow-Origin` header,
so a page of another site cannot read an answer, and cannot send a
header with a token.
A post that a browser marks as from another site (`Sec-Fetch-Site:
cross-site`) is refused with 403 on each route of the world's address,
the routes that need no token with it: the switch's server has the rule
for the whole address. The world's own pages post from the same origin,
and a tool sends no such mark.

### The world's address (`skyd -console`, the core of a world on several machines)

| Route | Method | Who may call it | What it changes |
| --- | --- | --- | --- |
| `/`, `/world.json`, `/runs`, `/runs.json`, `/run/{id}` | GET | anyone | nothing |
| `/ops/`, `/ops/{carrier}`, `/noc/{carrier}`, `/rm/{carrier}`, `/audit`, `/audit/{carrier}`, `/replay/{id}`, `/eye`, `/fleet`, `/stats` | GET | anyone | nothing. Each is a page. |
| `/carriers.json`, `/worlds.json`, `/world/manifest.json`, `/economy.json`, `/fares.json`, `/agencies.json`, `/ventures.json`, `/settlement.json`, `/dayplan.json`, `/invariants.json`, `/billing.json`, `/settlement/…`, `/billing/…`, `/ret/…`, `/recordings.json`, `/recording/{id}`, `/audit.json`, `/stats/data.json` | GET | anyone | nothing |
| `/eye/land.json`, `/eye/world.json`, `/eye/weather.json`, `/eye/planes.json`, `/eye/stream`, `/eye/flight/{flight}`, `/fleet/nodes.json`, `/fleet/node/{code}/messages.json`, `/fleet/node/{code}/message/{id}`, `/fleet/node/{code}/detail.json` | GET | anyone | nothing. A server holds 256 streams at the most. |
| `/carrier/{carrier}/state`, `inbox`, `open`, `events`, `tape`, `recording.json`, `audit`, `crew`, `crew/{id}`, `noc`, `aircraft`, `flow`, `rm`, `rm/flight`, `rm/trips`, `economy`, `turn`, `finance`, `growth`, `schedule`, `reaccom`, `dispatch`, `recovery` | GET | anyone. With a holder's token, `inbox?mine=1` and `open` answer for that holder. | nothing |
| `/carrier/{carrier}/take` | POST | anyone, for a seat that nobody holds | the seat has a holder, and the answer has its token |
| `/carrier/{carrier}/release` | POST | a holder | the seat's holder gives the seat up. A role's holder gives the role up. |
| `/carrier/{carrier}/roles`, `roles/back` | POST | the seat | a role is made, with its token in the answer, or taken back |
| `/carrier/{carrier}/departments`, `decide`, `act` | POST | the holder of the department | a department's mode, the answer to a decision, a lever |
| `/carrier/{carrier}/note` | POST | a holder | a line of the carrier's tape |
| `/carrier/{carrier}/export`, `export/{set}.{csv,jsonl}` | GET | a holder of the carrier, or the operator | nothing |
| `/carrier/{carrier}/pack` | GET | the seat of a carrier that is claimed, or the operator. The operator only, for a carrier that the world is started without. | nothing. The answer has the link token of the carrier. |
| `/carrier/{carrier}/claim`, `unclaim` | POST | the seat | the carrier goes to the holder's own node with a new link token, or back to the world |
| `/carrier/{carrier}/node` | POST | the seat | the address of the holder's node, which the world then calls |
| `/carrier/{carrier}/noc/project` | POST | anyone | nothing. It takes 1 of 2 places for a projection. |
| `/carrier/{carrier}/rm/whatif` | POST | anyone | nothing. 1 trial runs for a carrier at a time, for 90 s at the most. |
| `/eye/chaos`, `/noc/inject` | POST | anyone, 1 act in 30 s for an address. The operator has no limit. | an airport closes or opens, or an event is added to the day of each carrier |
| `/eye/time` | POST | the operator | the pace of the world |
| `/fleet/node/{code}/link` | POST | the operator | the link of a carrier is cut or put back |
| `/run/start`, `/run/stop`, `/run/event` | POST | the operator | a run, and its planned events |
| `/audit/check.json` | GET | the operator | nothing. It reads the audit's whole file. |
| `/federation/world` | POST | anyone, 1 hello in 10 s for an address | a world joins: a trunk, and routes for names and addresses that this world does not have. A hello with the code of a joined world and another token is refused while that world's trunk is up. |
| `/federation/register`, `/federation/token`, `/federation/event`, `/federation/state/{peer}`, `/federation/recording/{id}` | POST, GET, PUT | the machines of this world, with the link secret | the list of machines, the link token of a carrier, the saved state, a recording |
| `/shard/revenue`, `/shard/revenue.json` | GET | anyone | nothing |
| `/shard/revenue`, `/shard/revenue.json` | POST | the machines of this world | the revenue feed |
| `/node/{code}/…` | GET, HEAD | anyone, but for `api/admin/…`, which nobody reaches | nothing |
| `/node/{code}/…` | each other method | the seat of that carrier | the carrier's own system: a booking, a cancellation, a boarding |
| `/switch/`, `/switch/api/…` | GET, HEAD | anyone, but for `api/admin/…`, which is the operator's | nothing |
| `/switch/api/…`, `/switch/ndc` | each other method | the operator | the switch books, sends a stored message again, works a queue |
| `/healthz`, `/readyz`, `/metrics` | GET | anyone | nothing |
| each route under `/api/`, and `/ndc`, at the root of the address | each | the operator, with `Authorization: Bearer` and the link secret. A visitor reads the same under `/switch/`. | as under `/switch/` |
| `/switch/{any route of this table}` | as the route | as the route | as the route |
| `/debug/pprof/…` (`-pprof`, off by default, a server of its own) | GET | a program on the machine: the address is a loopback address, and a web page is refused | nothing. The command line of the process is not served. |

### A region or a distribution system of a world on several machines

These servers are on the private network of the deployment. The core
passes a visitor's request on to them.

| Route | Method | Who may call it | What it changes |
| --- | --- | --- | --- |
| the routes of a carrier of the table above | as above | as above. The seat is on the machine that runs the carrier. | as above |
| `/shard/summary.json`, `/shard/flight/{flight}`, `/shard/dcs/{flight}`, `/shard/invariants.json`, `/healthz` | GET | each machine that reaches the address | nothing |
| `/shard/world`, `/shard/event`, `/shard/aloft`, `/shard/noc/inject` | POST | the machines of this world | a joined world, an event, a sum of the ledger, an event of the day |

### The tools of a seat over HTTP (`skyagent -http`)

| Route | Method | Who may call it | What it changes |
| --- | --- | --- | --- |
| `/`, `/tools` | GET | a program that reaches the address, and no web page | nothing |
| `/call/{tool}` | POST | a program that reaches the address, and no web page | each thing that the seat can change |
| `/export/{carrier}/{file}` | GET | a program that reaches the address, and no web page | nothing |

The tools over stdio (`skyagent` with no `-http`) and `skynoc` have no
server.

### The link ports

| Port | Who may connect | Guard |
| --- | --- | --- |
| the link listener (7000 and 7001 on the demo) | anyone | a hello with a name and the token of that name. A claim has a token of its own. |
| the MATIP listener of a carrier whose transport is MATIP, on a port that the system picks | each program that reaches the port | none. See the decisions. |

## Decisions still open

The author must make these decisions. They are not patches. Decisions
10 to 18 were made on 31 December 2026: "Findings and fixes of 31
December 2026" says which are built. Decision 12 is made and not built:
it needs a list of networks on a jetway listener. The field names of
decision 13 and the commits of decision 18 are not built.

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

10. **The link token of a carrier that the world starts without.** A
    carrier of `-external` has no system of the world, and its token is
    the token of its name for the life of the link secret. The pack is
    for its seat and for the operator. A person who held the seat once
    keeps the token. The choices are a pack for the operator only, or a
    token for each seat, which the core and the regions then pass.
11. **A world that says hello again.** A world that starts again says
    hello with a new token, and this world gives the trunk to the new
    token. A stranger who knows the code of a joined world, which
    `/worlds.json` gives, takes its trunk with 1 request. The choices
    are the invitation of decision 2, a question to the URL that the
    world gave when it joined, or no new token while the trunk is up.
12. **The MATIP listeners.** A carrier whose transport is MATIP has a
    listener of its own on the switch, on a port that the system picks
    and on the address of `-link-bind`. A MATIP session has no token:
    each program that reaches the port is that carrier. On Fly the port
    is on the private network. On a machine with a public address and
    no firewall it is open. The choices are loopback only for these
    listeners, a list of networks that may connect, or no MATIP carrier
    in a world with a public bind.
13. **What a model reads.** A seat that a model holds reads names of
    holders, notes, the tape, the audit and the answers of a joined
    world. `FreeText` gives each a length and 1 line. Nothing in an
    answer of the tools says that these are the words of another party,
    and the tools have no instruction about them. The choices are a
    field name for each such text, a sentence in each tool's
    description, or instructions of the server.
14. **The reads of a jetway node that its admin token leaves open.**
    The stream of events, the insights, the departure control and the
    operations desk answer with no token, and the stream has each
    record that changes. A public board needs them open. The choice is
    which reads a node with a token gives to a stranger.
15. **A request of another site to a jetway console with no token.**
    The default console is on loopback with no token, and a page in a
    browser on that machine can post to it. The fix refuses a post that
    a browser marks as from another site. A script that posts with no
    type of its body then names one.
16. **A link that speaks for a carrier that it is not.** A schedule, an
    availability and a reply are applied for the carrier that the
    message names, on any link. Decision 5 is the origin of a message,
    and this is the carrier in its text. The fix applies them only for
    the carrier of the link, and a host of 2 carriers then has both in
    its configuration.
17. **Tenants on 1 database.** The retention of a jetway node deletes
    the records of each tenant of its database, and each tenant's admin
    token reaches it. A date of a message makes a partition.
18. **The build.** The workflows name their actions by tag and not by
    commit, and `ci.yml` and `gate.yml` name no permissions. The job
    that pushes the image has the right to write packages.

## Reporting

Open an issue at github.com/adamf/wholesky or github.com/adamf/jetway, or
email the author. All passenger data in a demo world is synthetic.
