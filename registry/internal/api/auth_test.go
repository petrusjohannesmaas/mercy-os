package api

import (
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestParseCredentials(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("pw"), bcrypt.MinCost)
	file := "# the developer\n\n  dev:" + string(hash) + "  \n#other:x\nsecond:" + string(hash) + "\n"
	c, err := ParseCredentials(strings.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Check("dev", "pw") || !c.Check("second", "pw") {
		t.Error("a listed user was refused")
	}
	if c.Check("dev", "other") || c.Check("other", "pw") || c.Check("", "") {
		t.Error("a wrong login was accepted")
	}
}

func TestParseCredentialsErrors(t *testing.T) {
	for name, file := range map[string]string{
		"no colon":      "justauser\n",
		"empty user":    ":$2a$10$abc\n",
		"not a hash":    "dev:plaintext\n",
		"password kept": "dev:hunter2\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseCredentials(strings.NewReader(file))
			if err == nil {
				t.Fatal("no error")
			}
			if strings.Contains(err.Error(), "hunter2") {
				t.Errorf("the error shows the secret: %v", err)
			}
		})
	}
}

func TestEmptyCredentials(t *testing.T) {
	c, err := ParseCredentials(strings.NewReader("# nobody yet\n\n"))
	if err != nil || !c.Empty() {
		t.Fatalf("err %v, empty %v", err, c.Empty())
	}
	var none *Credentials
	if !none.Empty() {
		t.Error("nil credentials must be empty")
	}
}
