// Command amplipi-sign makes, signs with and checks ML-DSA-87 release keys. See os/keys/README.md.
package main

import (
	"bytes"
	"encoding/base64"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/studcavity/AmpliPi/os/updater/sig"
)

const usage = `usage:
  amplipi-sign keygen --out-dir DIR
  amplipi-sign sign --seed-file F|- FILE        writes FILE.sig
  amplipi-sign verify --keys DIR FILE           checks FILE.sig; exit 0 or 1
  amplipi-sign endorse --seed-file F|- NEW.pub  writes NEW.pub.sig
The seed is read from the file, or stdin for "-", never from an argument.`

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "amplipi-sign:", err)
		os.Exit(1)
	}
}

func run(args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%s", usage)
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	outDir := fs.String("out-dir", "", "keygen: directory for the new key")
	seedFile := fs.String("seed-file", "", "sign, endorse: seed file, or - for stdin")
	keys := fs.String("keys", "", "verify: directory of trusted *.pub files")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	switch args[0] {
	case "keygen":
		if *outDir == "" || fs.NArg() != 0 {
			return fmt.Errorf("%s", usage)
		}
		return keygen(*outDir, stdout)
	case "sign", "endorse":
		if *seedFile == "" || fs.NArg() != 1 {
			return fmt.Errorf("%s", usage)
		}
		seed, err := readSeed(*seedFile, stdin)
		if err != nil {
			return err
		}
		file := fs.Arg(0)
		var msg []byte
		if args[0] == "sign" {
			if msg, err = os.ReadFile(file); err != nil {
				return err
			}
			s, err := sig.Sign(seed, msg)
			if err != nil {
				return err
			}
			return os.WriteFile(file+".sig", s, 0o644)
		}
		pub, err := readPub(file)
		if err != nil {
			return err
		}
		s, err := sig.EndorseKey(seed, pub)
		if err != nil {
			return err
		}
		return os.WriteFile(file+".sig", s, 0o644)
	case "verify":
		if *keys == "" || fs.NArg() != 1 {
			return fmt.Errorf("%s", usage)
		}
		trusted, err := sig.LoadTrustedKeys(*keys)
		if err != nil {
			return err
		}
		msg, err := os.ReadFile(fs.Arg(0))
		if err != nil {
			return err
		}
		s, err := os.ReadFile(fs.Arg(0) + ".sig")
		if err != nil {
			return err
		}
		if err := sig.Verify(trusted, msg, s); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "ok:", fs.Arg(0))
		return nil
	}
	return fmt.Errorf("%s", usage)
}

func readSeed(path string, stdin io.Reader) ([]byte, error) {
	var text []byte
	var err error
	if path == "-" {
		text, err = io.ReadAll(io.LimitReader(stdin, 1024))
	} else {
		text, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, err
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(text)))
	if err != nil || len(seed) != 32 {
		return nil, fmt.Errorf("the seed must be base64 of 32 bytes (is RELEASE_SIGNING_KEY set?)")
	}
	return seed, nil
}

func readPub(path string) ([]byte, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(strings.TrimSpace(string(text)))
}

func keygen(dir string, stdout io.Writer) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	seed, pub, err := sig.GenerateSeed()
	if err != nil {
		return err
	}
	pemBytes, err := sig.PublicKeyPEM(pub)
	if err != nil {
		return err
	}
	id := sig.KeyID(pub)
	base := filepath.Join(dir, "release-mldsa87-"+id)
	b64 := func(b []byte) []byte {
		return append(bytes.TrimSpace([]byte(base64.StdEncoding.EncodeToString(b))), '\n')
	}
	// O_EXCL: never overwrite an existing seed
	f, err := os.OpenFile(filepath.Join(dir, "signing.seed"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b64(seed)); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.WriteFile(base+".pub", b64(pub), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(base+".pem", pemBytes, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "key id %s: wrote signing.seed (keep secret), %s.pub and .pem\n", id, filepath.Base(base))
	return nil
}
