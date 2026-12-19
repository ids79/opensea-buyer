package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ethereum/go-ethereum/accounts/keystore"
	"github.com/ethereum/go-ethereum/crypto"
	"golang.org/x/term"
)

func readSecret(prompt string) ([]byte, error) {
	fmt.Print(prompt)

	password, err := term.ReadPassword(int(os.Stdin.Fd()))

	fmt.Println()

	return password, err
}

func main() {
	// Путь к хранилищу вне директории проекта.
	configDir, err := os.UserConfigDir()
	if err != nil {
		panic(err)
	}

	keyDir := filepath.Join(configDir, "ethereum-app", "keystore")

	err = os.MkdirAll(keyDir, 0o700)
	if err != nil {
		panic(err)
	}

	// Ввод существующего приватного ключа.
	rawKey, err := readSecret("Existing PRIVATE_KEY: ")
	if err != nil {
		panic(err)
	}
	defer clear(rawKey)

	privateKey, err := crypto.HexToECDSA(
		strings.TrimPrefix(string(rawKey), "0x"),
	)
	if err != nil {
		panic("Invalid private key")
	}

	// Ввод нового пароля для Keystore.
	password, err := readSecret("Create keystore password: ")
	if err != nil {
		panic(err)
	}
	defer clear(password)

	if len(password) < 12 {
		panic("Password must contain at least 12 characters")
	}

	ks := keystore.NewKeyStore(
		keyDir,
		keystore.StandardScryptN,
		keystore.StandardScryptP,
	)

	account, err := ks.ImportECDSA(
		privateKey,
		string(password),
	)
	if err != nil {
		panic(err)
	}

	fmt.Println("Wallet successfully imported!")
	fmt.Println("Address:", account.Address.Hex())
	fmt.Println("Keystore:", keyDir)
}
