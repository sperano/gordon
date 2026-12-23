# gordon-tui

A terminal client of Gordon's web API on its token listener (see
DEPLOYMENT.md, "API tokens (native clients)"): the inbox, the board, the chats and the task
pages are read over GraphQL (`/api/graphql`); a task page follows the
task's event stream (`/api/tasks/{id}/events`, server-sent events read
with `reqwest` and `eventsource-stream`) for its new entries, its live
run and the asks' replies as they stream; the reply box sends to the
ask lane (or any mode the task takes) from the terminal.

## Running it

Mint a token in the web app (Settings, API tokens), then:

```sh
export GORDON_URL=https://<the token listener's host>
mkdir -p ~/.config/gordon-tui
install -m 600 /dev/stdin ~/.config/gordon-tui/token <<< 'gordon_pat_...'
cargo run --release
```

The token is read from `GORDON_TOKEN`, else the file `--token-file`
(or `GORDON_TOKEN_FILE`) names, else `$XDG_CONFIG_HOME/gordon-tui/token`
(`~/.config/gordon-tui/token`). It is a bearer secret: the client refuses
plain `http` but to a loopback host unless `--allow-http` is passed.

### Keys

| Where | Keys |
| --- | --- |
| everywhere | `1`/`i` inbox, `2`/`b` board, `3`/`c` chats, `r` reload, `q` quit, `Ctrl+C` quit |
| lists | `j`/`k` or arrows move, `PgUp`/`PgDn`, `g`/`G` first/last, `Enter` open |
| board | `[` / `]` previous / next project (every project first) |
| task page | `a` (or `m`) reply box, `j`/`k` scroll, `PgUp`/`PgDn`, `G` back to the tail, `Tab` thread or run pane, `Esc` back |
| reply box | `Enter` send, `Tab` next mode (the task's `messageModes`, ask first when it takes one), `Alt+Enter` or `Ctrl+J` new line, `Esc` close |

The inbox and the board are read again every 30 s while shown (they
have no stream). A task page reads up to five transcript pages, then
follows the stream after the last entry; it reconnects as the web app
does (3 s, doubling to 30 s, a 429's `Retry-After` honoured) and stops
on a refused token, a task gone or an event it cannot read (`r` reads
the page again). A send that fails without an answer keeps its text and
its idempotency key, so `Enter` retries it and Gordon decides it once;
editing the text or changing the mode before the retry takes a new key.

### The ask lane from a shell

```sh
gordon-tui ask --task 151 'why does the board skip archived projects?'
gordon-tui ask --project gordon 'where is the lease fenced?'
gordon-tui ask --global 'what failed overnight?'
```

`ask` sends one `ASK` message, prints the reply as its drafts stream
(without its control characters, so no escape sequence reaches the
terminal) and
exits 0 once the reply is recorded; it exits 1 on a refusal (the refused
command's notice), a task that takes no ask, a stream that ends, or no
reply within `--timeout` seconds (600 by default). The reply followed is
the first ask reply recorded after the message, so a second ask sent to
the same task at the same moment may be printed instead.

## Checks

```sh
cargo fmt --check
cargo clippy --all-targets -- -D warnings
cargo test
```

The tests use an in-process fake server (`wiremock`), never a live
Gordon. `testdata/operations.graphql` holds every GraphQL operation the
client sends; a test keeps it equal to the code (`UPDATE_OPERATIONS=1
cargo test` rewrites it), and Gordon's
`internal/webapi` `TestTerminalClientOperationsFitTheSchema` validates
it against the schema and the complexity bound.

## Not done yet

- Task commands beyond messages (start, cancel, merge when green,
  relations, subtask approvals), creating a task, search.
- Markdown is shown as its text; imported HTML is reduced to text.
- The run pane shows the newest followed run only.
