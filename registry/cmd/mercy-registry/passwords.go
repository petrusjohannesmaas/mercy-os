package main

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// maxPasswordBytes is all that bcrypt reads of a password.
const maxPasswordBytes = 72

// passwordCost is a variable so tests can hash quickly.
var passwordCost = 12

// errUsage means the usage text was already printed or the arguments were wrong.
var errUsage = errors.New("usage")

// hashPasswordCommand prints a line for the credentials file.
func hashPasswordCommand(args []string, t terminal) error {
	if len(args) != 1 {
		fmt.Fprintln(t.err, "usage: mercy-registry hash-password USER < password-file")
		return errUsage
	}
	user := args[0]
	if user == "" || strings.ContainsAny(user, ":\r\n") {
		return errors.New("the user name must not be empty or contain a colon or a line break")
	}
	raw, err := io.ReadAll(io.LimitReader(t.in, 4096))
	if err != nil {
		return err
	}
	password := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
	switch {
	case password == "":
		return errors.New("the password is empty")
	case len(password) > maxPasswordBytes:
		return fmt.Errorf("the password is longer than %d bytes, which is all bcrypt reads", maxPasswordBytes)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), passwordCost)
	if err != nil {
		return err
	}
	fmt.Fprintf(t.out, "%s:%s\n", user, hash)
	return nil
}
