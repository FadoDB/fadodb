package store

import (
	"context"
	"database/sql"
	"os"
	"strconv"
	"time"
)

// A database on Postgres is held alone (ADR-0059, item 7; ADR-0104) by
// a lock of Postgres in place of a lock on a file: an advisory lock
// whose number is made from the schema's name, held by the connection
// the store writes through, which it keeps for as long as the database
// is open. Postgres drops the lock when that connection ends, however
// the program ends, so a hold never outlives its program. Whoever is
// refused is told who holds the database: the holder names itself on
// that connection.

// heldLockSQL is the number of the lock of the schema the connection is
// in.
const heldLockSQL = `hashtextextended('fadodb held: ' || current_schema(), 0)`

// holdPostgres takes the database for this program alone, on its
// writer's connection, when holder names the program; and refuses with
// in_use a database another program holds alone. A program that does
// not hold the database alone takes the lock only to look, and gives it
// back. shown is the address as it is said.
func holdPostgres(ctx context.Context, writer *sql.Conn, shown, holder string, now time.Time) error {
	if holder == "" {
		var free bool
		if err := writer.QueryRowContext(ctx, "SELECT pg_try_advisory_lock_shared("+heldLockSQL+")").Scan(&free); err != nil {
			return storageErr("look at the lock of the database", err)
		}
		if !free {
			return inUse(shown, heldByPostgres(ctx, writer))
		}
		if _, err := writer.ExecContext(ctx, "SELECT pg_advisory_unlock_shared("+heldLockSQL+")"); err != nil {
			return storageErr("give the lock of the database back", err)
		}
		return nil
	}
	for try := 0; ; try++ {
		var got bool
		if err := writer.QueryRowContext(ctx, "SELECT pg_try_advisory_lock("+heldLockSQL+")").Scan(&got); err != nil {
			return storageErr("take the lock of the database", err)
		}
		if got {
			break
		}
		if try == holdTries-1 {
			return inUse(shown, heldByPostgres(ctx, writer))
		}
		time.Sleep(holdPause)
	}
	// Whoever is refused is told who holds the database. Postgres keeps
	// 63 bytes of a connection's name.
	line := holder + " (process " + strconv.Itoa(os.Getpid()) + ") since " + now.UTC().Format("2006-01-02 15:04:05") + " UTC"
	if _, err := writer.ExecContext(ctx, "SELECT set_config('application_name', ?, false)", line); err != nil {
		return storageErr("write the lock of the database", err)
	}
	return nil
}

// heldByPostgres reads who holds the database, as the holder named its
// connection: Postgres lists a lock with the two halves of its number.
func heldByPostgres(ctx context.Context, conn *sql.Conn) string {
	var by sql.NullString
	_ = conn.QueryRowContext(ctx, `SELECT a.application_name FROM pg_locks l JOIN pg_stat_activity a ON a.pid = l.pid`+
		` WHERE l.locktype = 'advisory' AND l.granted AND l.mode = 'ExclusiveLock' AND l.objsubid = 1 AND l.database = (SELECT oid FROM pg_database WHERE datname = current_database())`+
		` AND ((l.classid::bigint << 32) | l.objid::bigint) = `+heldLockSQL+` LIMIT 1`).Scan(&by)
	return by.String
}
