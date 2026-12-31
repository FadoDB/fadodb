// Package secret finds the secrets of the connections of a database
// (ADR-0059, item 5), for fadodb serve and for the library of C
// (ADR-0101): a secret is never in a definition, in the settings or on
// a command line. The secret token of the connection slack is in one of
// two places:
//
//   - the file slack/token in the directory of secrets, when there is
//     one;
//   - the environment, as FADODB_SECRET_SLACK__TOKEN.
//
// The file is looked for first. Both are read again for every request,
// so a secret is changed without a restart.
package secret

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/FadoDB/fadodb/internal/model"
)

// Finder finds secrets in a directory and the environment.
type Finder struct {
	// Dir is the directory of secrets, "" when none was given.
	Dir string
	// Env reads a variable of the environment; os.LookupEnv.
	Env func(string) (string, bool)
	// Holder is who looks, as the words of an error say it: the
	// server, or the program that loaded the library.
	Holder string
}

// Max is the longest secret read from a file.
const Max = 64 << 10

// File is where the secret of a connection is in the directory of
// secrets: the connection's name as a directory and the secret's as a
// file, both in small letters, since names differ in case nowhere in
// the engine.
func File(connection, name string) string {
	return strings.ToLower(connection) + "/" + strings.ToLower(name)
}

// Variable is the variable of the environment that holds the
// secret of a connection. The two names are joined by two underscores,
// which no name holds (ADR-0031), so the variable of one connection is
// never the variable of another: with one underscore, the secret c of a
// connection a_b and the secret b_c of a connection a would be one
// variable, and a definition could read the first to send it to the
// hosts of the second.
func Variable(connection, name string) string {
	return "FADODB_SECRET_" + strings.ToUpper(connection) + "__" + strings.ToUpper(name)
}

// Find answers the secret of a connection, as fado.Options.Secrets asks
// it at every request. The error is why there is none, in words that
// name no directory of the machine and never a value: the engine keeps
// them with the action that was not sent.
func (f *Finder) Find(_ context.Context, connection, name string) (string, error) {
	// The engine asks for the names of a definition, which are names. A
	// name that is none is never made a path.
	if model.NameReason(connection) != "" || model.NameReason(name) != "" {
		return "", errors.New("it has no name a secret is kept under")
	}
	file, variable := File(connection, name), Variable(connection, name)
	if f.Dir != "" {
		value, err := f.read(connection, name)
		switch {
		case err == nil && value == "":
			return "", fmt.Errorf("the file %s of the %s's secrets directory is empty", file, f.Holder)
		case err == nil:
			return value, nil
		case !errors.Is(err, fs.ErrNotExist):
			return "", fmt.Errorf("the file %s of the %s's secrets directory cannot be read: %v", file, f.Holder, err)
		}
	}
	if value, set := f.Env(variable); set && value != "" {
		return value, nil
	}
	if f.Dir == "" {
		return "", fmt.Errorf("the %s's environment has no %s, and the %s was given no secrets directory, where it would be the file %s", f.Holder, variable, f.Holder, file)
	}
	return "", fmt.Errorf("the %s's secrets directory has no file %s, and its environment no %s", f.Holder, file, variable)
}

// read reads the file of a secret, without the end of line a file is
// usually written with.
func (f *Finder) read(connection, name string) (string, error) {
	file, err := os.Open(filepath.Join(f.Dir, strings.ToLower(connection), strings.ToLower(name)))
	if err != nil {
		return "", plain(err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, Max+1))
	if err != nil {
		return "", plain(err)
	}
	if len(data) > Max {
		return "", fmt.Errorf("it is longer than %d bytes", Max)
	}
	return strings.TrimRight(string(data), "\r\n"), nil
}

// plain is the error of a file without its path: where the secrets are
// on the machine is the operator's to know.
func plain(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

// ownFolder is where the organisation's own secrets of the connections
// the operator lends its secrets for are, in the directory of secrets
// (ADR-0134, item 1). No connection has the name: a name has no dot.
const ownFolder = ".own"

// ReadOwn answers the organisation's own secret of a connection, kept
// apart from the one Find gives (ADR-0134, item 1). It looks in one
// place and never in the environment, which is the operator's. The error
// is why there is none, in words that name no directory of the machine.
func ReadOwn(dir, connection, name string) (string, error) {
	if dir == "" {
		return "", errors.New("the server was given no secrets directory, where the organisation's own secret would be")
	}
	if model.NameReason(connection) != "" || model.NameReason(name) != "" {
		return "", errors.New("it has no name a secret is kept under")
	}
	f := Finder{Dir: filepath.Join(dir, ownFolder)}
	value, err := f.read(connection, name)
	switch {
	case errors.Is(err, fs.ErrNotExist), err == nil && value == "":
		return "", errors.New("the organisation's own secret is not set; an administrator sets it with set_secret")
	case err != nil:
		return "", fmt.Errorf("the organisation's own secret cannot be read: %v", err)
	}
	return value, nil
}

// WriteOwn puts the organisation's own secret of a connection where
// ReadOwn reads it, as Write puts one of the server's (ADR-0134, item 2).
func WriteOwn(dir, connection, name, value string) error {
	if dir == "" {
		return errors.New("there is no secrets directory")
	}
	return Write(filepath.Join(dir, ownFolder), connection, name, value)
}

// RemoveOwn takes the organisation's own secret of a connection away
// (ADR-0147, item 8). One that is not there is gone already.
func RemoveOwn(dir, connection, name string) error {
	if dir == "" {
		return errors.New("there is no secrets directory")
	}
	if model.NameReason(connection) != "" || model.NameReason(name) != "" {
		return errors.New("it has no name a secret is kept under")
	}
	err := os.Remove(filepath.Join(dir, ownFolder, strings.ToLower(connection), strings.ToLower(name)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return plain(err)
	}
	return nil
}

// ErrHeldInEnvironment is the refusal of Write's caller when the
// environment already gives the secret: it is the operator's there, and
// a file would shadow it, since the directory is read first (ADR-0126,
// item 2).
var ErrHeldInEnvironment = errors.New("the secret is given in the environment, which is the operator's")

// Write puts the secret of a connection into the directory of secrets,
// whole, as Find reads it: the connection's directory is made when there
// is none, readable by the process's own user alone, and the file is
// written beside it and moved into its place, so a request never reads
// half a secret (ADR-0126, item 2). The error names no directory of the
// machine and never the value.
func Write(dir, connection, name, value string) error {
	if dir == "" {
		return errors.New("there is no secrets directory")
	}
	if model.NameReason(connection) != "" || model.NameReason(name) != "" {
		return errors.New("it has no name a secret is kept under")
	}
	if value == "" || len(value) > Max {
		return fmt.Errorf("a secret is from 1 to %d bytes", Max)
	}
	folder := filepath.Join(dir, strings.ToLower(connection))
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return plain(err)
	}
	temp, err := os.CreateTemp(folder, "."+strings.ToLower(name)+".*")
	if err != nil {
		return plain(err)
	}
	gone := func(err error) error {
		temp.Close()
		os.Remove(temp.Name())
		return plain(err)
	}
	if err := temp.Chmod(0o600); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		return gone(err)
	}
	if _, err := temp.WriteString(value); err != nil {
		return gone(err)
	}
	if err := temp.Sync(); err != nil {
		return gone(err)
	}
	if err := temp.Close(); err != nil {
		os.Remove(temp.Name())
		return plain(err)
	}
	if err := os.Rename(temp.Name(), filepath.Join(folder, strings.ToLower(name))); err != nil {
		os.Remove(temp.Name())
		return plain(err)
	}
	return nil
}
