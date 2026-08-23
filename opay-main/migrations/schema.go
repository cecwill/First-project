// Package migrations embeds schema.sql into the binary at compile time, so
// applying it never depends on the source tree being present on disk at
// runtime (internal/database.RunMigration previously located this file via
// runtime.Caller(0) relative to the .go source file's own build-time path -
// works under `go run`, but breaks in any compiled binary, including every
// container image this service has ever shipped, since the final image
// stage never copied migrations/ in).
package migrations

import _ "embed"

//go:embed schema.sql
var Schema string
