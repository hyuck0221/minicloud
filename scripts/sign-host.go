// Release-only Ed25519 signing tool. Only the public key goes into the host build.
package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"log"
	"os"
)

func main() {
	seed, err := base64.StdEncoding.DecodeString(os.Getenv("HOST_UPDATE_SEED"))
	if err != nil || len(seed) != ed25519.SeedSize {
		log.Fatal("HOST_UPDATE_SEED must contain 32 base64-encoded bytes")
	}
	key := ed25519.NewKeyFromSeed(seed)
	switch {
	case len(os.Args) == 2 && os.Args[1] == "public":
		fmt.Println(base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)))
	case len(os.Args) == 3 && os.Args[1] == "sign":
		path := os.Args[2]
		data, err := os.ReadFile(path)
		if err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(path+".sig", ed25519.Sign(key, data), 0644); err != nil {
			log.Fatal(err)
		}
	default:
		log.Fatal("usage: go run scripts/sign-host.go public | sign <zip>")
	}
}
