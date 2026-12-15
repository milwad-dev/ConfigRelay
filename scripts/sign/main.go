// Command sign signs the final checksums without placing the private key in
// command arguments, release artifacts or the build environment.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"log"
	"os"
)

func main() {
	if len(os.Args) == 3 && os.Args[1] == "generate" {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			log.Fatal(err)
		}
		file, err := os.OpenFile(os.Args[2], os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			log.Fatal(err)
		}
		_, err = file.WriteString(base64.StdEncoding.EncodeToString(priv.Seed()))
		if closeErr := file.Close(); err != nil || closeErr != nil {
			log.Fatal("cannot write signing seed")
		}
		fmt.Println(base64.StdEncoding.EncodeToString(pub))
		return
	}
	if len(os.Args) != 2 {
		log.Fatal("expected release tag or generate <private seed file>")
	}
	seed, err := base64.StdEncoding.Strict().DecodeString(os.Getenv("UPDATE_SIGNING_SEED"))
	if err != nil || len(seed) != ed25519.SeedSize {
		log.Fatal("invalid signing seed")
	}
	key := ed25519.NewKeyFromSeed(seed)
	if base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)) != os.Getenv("UPDATE_PUBLIC_KEY") {
		log.Fatal("update key pair mismatch")
	}
	data, err := os.ReadFile("dist/SHA256SUMS")
	if err != nil {
		log.Fatal(err)
	}
	signature := ed25519.Sign(key, append([]byte("ConfigRelay "+os.Args[1]+"\n"), data...))
	if err := os.WriteFile("dist/SHA256SUMS.sig", signature, 0644); err != nil {
		log.Fatal(err)
	}
}
