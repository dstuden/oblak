# Go + SQLite, shipped as one binary

The backend is Go and the database is SQLite (via `modernc.org/sqlite`, pure Go, no cgo). The React frontend is embedded into the Go binary, so the whole platform runs as `./oblak` on the host. We chose Go because Docker's own SDK is Go and first-class. We chose SQLite because a demo platform shouldn't need a database server. We use plain `database/sql` with one embedded `schema.sql` (no ORM, no migration tool) to keep the stack small for a student team.

## Considered Options

- **Python FastAPI + docker-py**: viable and easier for some teammates, but the Docker SDK is less complete and it doesn't ship as a single binary.
- **Postgres**: unnecessary operational weight for a single-host demo.
- **Running the panel itself in a container**: needs `/var/run/docker.sock` mounted inside, which is fiddly and confusing to demo. The panel runs directly on the host instead.
