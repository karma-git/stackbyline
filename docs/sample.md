A running process can still be waiting for its database. Before sending traffic to a new server, check **readiness** from the same host.

## Try it locally

```sh
curl -fsS http://127.0.0.1:38132/readyz
```

A successful response means the server can reach PostgreSQL. If the check fails, look at the database logs before restarting the app.

## Before switching traffic

- Open a published article as a reader.
- Check that the code block and headings survived the move.
- Keep the old deployment available until the new one passes both checks.
