package crypto

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/cometbft/cometbft/crypto"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"

	errorsmod "cosmossdk.io/errors"

	"github.com/cosmos/cosmos-sdk/codec/legacy"
	"github.com/cosmos/cosmos-sdk/crypto/keys/bcrypt"
	cryptotypes "github.com/cosmos/cosmos-sdk/crypto/types"
	"github.com/cosmos/cosmos-sdk/crypto/xsalsa20symmetric"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
)

const (
	blockTypePrivKey = "TENDERMINT PRIVATE KEY"
	blockTypeKeyInfo = "TENDERMINT KEY INFO"
	blockTypePubKey  = "TENDERMINT PUBLIC KEY"

	defaultAlgo = "secp256k1"

	headerVersion = "version"
	headerType    = "type"
)

var (
	kdfHeader = "kdf"
	kdfBcrypt = "bcrypt"
	kdfArgon2 = "argon2"
)

const (
	argon2Time    = 1
	argon2Memory  = 64 * 1024
	argon2Threads = 4
)

// BcryptSecurityParameter is security parameter var, and it can be changed within the lcd test.
// Making the bcrypt security parameter a var shouldn't be a security issue:
// One can't verify an invalid key by maliciously changing the bcrypt
// parameter during a runtime vulnerability. The main security
// threat this then exposes would be something that changes this during
// runtime before the user creates their key. This vulnerability must
// succeed to update this to that same value before every subsequent call
// to the keys command in future startups / or the attacker must get access
// to the filesystem. However, with a similar threat model (changing
// variables in runtime), one can cause the user to sign a different tx
// than what they see, which is a significantly cheaper attack then breaking
// a bcrypt hash. (Recall that the nonce still exists to break rainbow tables)
// For further notes on security parameter choice, see README.md
var BcryptSecurityParameter uint32 = 12

//-----------------------------------------------------------------
// add armor

// ArmorInfoBytes returns the info from info bytes.
func ArmorInfoBytes(bz []byte) string {
	header := map[string]string{
		headerType:    "Info",
		headerVersion: "0.0.0",
	}

	return EncodeArmor(blockTypeKeyInfo, header, bz)
}

// ArmorPubKeyBytes return the pubkey from info bytes.
func ArmorPubKeyBytes(bz []byte, algo string) string {
	header := map[string]string{
		headerVersion: "0.0.1",
	}
	if algo != "" {
		header[headerType] = algo
	}

	return EncodeArmor(blockTypePubKey, header, bz)
}

//-----------------------------------------------------------------
// remove armor

// UnarmorInfoBytes returns the info bytes from an armored string.
func UnarmorInfoBytes(armorStr string) ([]byte, error) {
	bz, header, err := unarmorBytes(armorStr, blockTypeKeyInfo)
	if err != nil {
		return nil, err
	}

	if header[headerVersion] != "0.0.0" {
		return nil, fmt.Errorf("unrecognized version: %v", header[headerVersion])
	}

	return bz, nil
}

// UnarmorPubKeyBytes returns the pubkey byte slice, a string of the algo type, and an error
func UnarmorPubKeyBytes(armorStr string) (bz []byte, algo string, err error) {
	bz, header, err := unarmorBytes(armorStr, blockTypePubKey)
	if err != nil {
		return nil, "", fmt.Errorf("couldn't unarmor bytes: %w", err)
	}

	switch header[headerVersion] {
	case "0.0.0":
		return bz, defaultAlgo, err
	case "0.0.1":
		if header[headerType] == "" {
			header[headerType] = defaultAlgo
		}

		return bz, header[headerType], err
	case "":
		return nil, "", fmt.Errorf("header's version field is empty")
	default:
		err = fmt.Errorf("unrecognized version: %v", header[headerVersion])
		return nil, "", err
	}
}

func unarmorBytes(armorStr, blockType string) (bz []byte, header map[string]string, err error) {
	bType, header, bz, err := DecodeArmor(armorStr)
	if err != nil {
		return bz, header, err
	}

	if bType != blockType {
		err = fmt.Errorf("unrecognized armor type %q, expected: %q", bType, blockType)
		return bz, header, err
	}

	return bz, header, err
}

//-----------------------------------------------------------------
// encrypt/decrypt with armor

// EncryptArmorPrivKey encrypts and armors the private key.
func EncryptArmorPrivKey(privKey cryptotypes.PrivKey, passphrase, algo string) string {
	saltBytes, encBytes := encryptPrivKey(privKey, passphrase)
	header := map[string]string{
		kdfHeader: kdfArgon2,
		"salt":    fmt.Sprintf("%X", saltBytes),
	}

	if algo != "" {
		header[headerType] = algo
	}

	armorStr := EncodeArmor(blockTypePrivKey, header, encBytes)

	return armorStr
}

func encryptPrivKey(privKey cryptotypes.PrivKey, passphrase string) (saltBytes, encBytes []byte) {
	saltBytes = crypto.CRandBytes(16)

	key := argon2.IDKey([]byte(passphrase), saltBytes, argon2Time, argon2Memory, argon2Threads, chacha20poly1305.KeySize)
	privKeyBytes := legacy.Cdc.MustMarshal(privKey)

	aead, err := chacha20poly1305.New(key)
	if err != nil {
		panic(errorsmod.Wrap(err, "error generating cypher from key"))
	}

	nonce := make([]byte, aead.NonceSize(), aead.NonceSize()+len(privKeyBytes)+aead.Overhead()) // Nonce is fixed to maintain consistency, each key is generated at every encryption using a random salt.

	encBytes = aead.Seal(nil, nonce, privKeyBytes, nil)

	return saltBytes, encBytes
}

// UnarmorDecryptPrivKey returns the privkey byte slice, a string of the algo type, and an error
func UnarmorDecryptPrivKey(armorStr, passphrase string) (privKey cryptotypes.PrivKey, algo string, err error) {
	blockType, header, encBytes, err := DecodeArmor(armorStr)
	if err != nil {
		return privKey, "", err
	}

	if blockType != blockTypePrivKey {
		return privKey, "", fmt.Errorf("unrecognized armor type: %v", blockType)
	}

	if header[kdfHeader] != kdfBcrypt && header[kdfHeader] != kdfArgon2 {
		return privKey, "", fmt.Errorf("unrecognized KDF type: %v", header[kdfHeader])
	}

	if header["salt"] == "" {
		return privKey, "", fmt.Errorf("missing salt bytes")
	}

	saltBytes, err := hex.DecodeString(header["salt"])
	if err != nil {
		return privKey, "", fmt.Errorf("error decoding salt: %v", err.Error())
	}

	privKey, err = decryptPrivKey(saltBytes, encBytes, passphrase, header[kdfHeader])

	if header[headerType] == "" {
		header[headerType] = defaultAlgo
	}

	return privKey, header[headerType], err
}

func decryptPrivKey(saltBytes, encBytes []byte, passphrase, kdf string) (privKey cryptotypes.PrivKey, err error) {
	// Key derivation
	var (
		key          []byte
		privKeyBytes []byte
	)

	// Since the argon2 key derivation and chacha encryption was implemented together, it is not possible to have mixed kdf and encryption algorithms
	switch kdf {
	case kdfArgon2:
		key = argon2.IDKey([]byte(passphrase), saltBytes, argon2Time, argon2Memory, argon2Threads, chacha20poly1305.KeySize)

		aead, err := chacha20poly1305.New(key)
		if err != nil {
			return privKey, errorsmod.Wrap(err, "Error generating aead cypher for key.")
		} else if len(encBytes) < aead.NonceSize() {
			return privKey, errorsmod.Wrap(nil, "Encrypted bytes length is smaller than aead nonce size.")
		}
		nonce := make([]byte, aead.NonceSize(), aead.NonceSize()+len(privKeyBytes)+aead.Overhead())
		privKeyBytes, err = aead.Open(nil, nonce, encBytes, nil) // Decrypt the message and check it wasn't tampered with.
		if err != nil {
			return privKey, sdkerrors.ErrWrongPassword
		}
	case kdfBcrypt:
		key, err = bcrypt.GenerateFromPassword(saltBytes, []byte(passphrase), BcryptSecurityParameter)
		if err != nil {
			return privKey, errorsmod.Wrap(err, "Error generating bcrypt cypher for key.")
		}
		key = crypto.Sha256(key) // Get 32 bytes
		privKeyBytes, err = xsalsa20symmetric.DecryptSymmetric(encBytes, key)

		if errors.Is(err, xsalsa20symmetric.ErrCiphertextDecrypt) {
			return privKey, sdkerrors.ErrWrongPassword
		}
	default:
		return privKey, errorsmod.Wrap(nil, fmt.Sprintf("Unrecognized key derivation function (kdf) header: %s.", kdf))
	}

	if err != nil {
		return privKey, err
	}

	return legacy.PrivKeyFromBytes(privKeyBytes)
}

//-----------------------------------------------------------------
// encode/decode with armor

func EncodeArmor(blockType string, headers map[string]string, data []byte) string {
	buf := new(bytes.Buffer)
	w, err := armor.Encode(buf, blockType, headers)
	if err != nil {
		panic(fmt.Errorf("could not encode ascii armor: %w", err))
	}
	_, err = w.Write(data)
	if err != nil {
		panic(fmt.Errorf("could not encode ascii armor: %w", err))
	}
	err = w.Close()
	if err != nil {
		panic(fmt.Errorf("could not encode ascii armor: %w", err))
	}
	return buf.String()
}

// © 2026 sunbird84
// DecodeArmor 使用有界且严格的格式校验解析 ASCII armor 数据块（包含头部限制、行长检查与 CRC-24 校验）。
// DecodeArmor decodes an ASCII armor block with bounded size and strict header, line-length, and CRC-24 checks.
func DecodeArmor(armorStr string) (blockType string, headers map[string]string, data []byte, err error) {
	const maxArmorSize = 1 << 20
	if len(armorStr) == 0 {
		return "", nil, nil, io.EOF
	}
	if len(armorStr) > maxArmorSize {
		return "", nil, nil, armorCorrupt()
	}

	normalized := strings.ReplaceAll(armorStr, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	lines := strings.Split(strings.TrimSpace(normalized), "\n")
	if len(lines) < 4 {
		return "", nil, nil, armorCorrupt()
	}

	const beginPrefix = "-----BEGIN "
	const markerSuffix = "-----"
	begin := strings.TrimSpace(lines[0])
	if !strings.HasPrefix(begin, beginPrefix) || !strings.HasSuffix(begin, markerSuffix) {
		return "", nil, nil, armorCorrupt()
	}
	blockType = strings.TrimSuffix(strings.TrimPrefix(begin, beginPrefix), markerSuffix)
	if blockType == "" || strings.ContainsAny(blockType, "\r\n") {
		return "", nil, nil, armorCorrupt()
	}
	endMarker := "-----END " + blockType + "-----"

	headers = make(map[string]string)
	lineIndex := 1
	for ; lineIndex < len(lines); lineIndex++ {
		line := strings.TrimSpace(lines[lineIndex])
		if line == "" {
			lineIndex++
			break
		}
		if len(line) > 256 || len(headers) >= 32 {
			return "", nil, nil, armorCorrupt()
		}
		key, value, ok := strings.Cut(line, ":")
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if !ok || !validArmorHeader(key, value) {
			return "", nil, nil, armorCorrupt()
		}
		if _, duplicate := headers[key]; duplicate {
			return "", nil, nil, armorCorrupt()
		}
		headers[key] = value
	}
	if lineIndex >= len(lines) {
		return "", nil, nil, armorCorrupt()
	}

	var body strings.Builder
	var expectedCRC []byte
	foundEnd := false
	for ; lineIndex < len(lines); lineIndex++ {
		line := strings.TrimSpace(lines[lineIndex])
		switch {
		case line == endMarker:
			foundEnd = true
			lineIndex++
		case strings.HasPrefix(line, "="):
			if len(line) != 5 || expectedCRC != nil {
				return "", nil, nil, armorCorrupt()
			}
			var decodeErr error
			expectedCRC, decodeErr = base64.StdEncoding.DecodeString(line[1:])
			if decodeErr != nil || len(expectedCRC) != 3 {
				return "", nil, nil, armorCorrupt()
			}
			lineIndex++
			if lineIndex >= len(lines) || strings.TrimSpace(lines[lineIndex]) != endMarker {
				return "", nil, nil, armorCorrupt()
			}
			foundEnd = true
			lineIndex++
		default:
			// © 2026 sunbird84
			// OpenPGP armor.Encode 在空负载时会输出 header 分隔空行与 blockEnd("\n=") 产生的单个空行；
			// 仅当正文为空且下一行紧接 CRC-24 校验行时跳过该单个空行，其余空行一律拒绝。
			// OpenPGP armor.Encode emits a single blank line before "\n=" for empty payloads;
			// skip it only when the body is empty and the very next line is a CRC-24 checksum line.
			if line == "" {
				if body.Len() == 0 && lineIndex+1 < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[lineIndex+1]), "=") {
					continue
				}
				return "", nil, nil, armorCorrupt()
			}
			if len(line) > 96 {
				return "", nil, nil, armorCorrupt()
			}
			body.WriteString(line)
			continue
		}
		break
	}
	// © 2026 sunbird84
	// 允许带合法 RFC 4880 CRC-24 校验行的空负载块正常解码，同时拒绝既无正文又无 CRC 的残缺块。
	// Allow valid empty-payload blocks carrying an RFC 4880 CRC-24 line while still rejecting truncated blocks with neither body nor CRC.
	if !foundEnd || (body.Len() == 0 && expectedCRC == nil) {
		return "", nil, nil, armorCorrupt()
	}
	for ; lineIndex < len(lines); lineIndex++ {
		if strings.TrimSpace(lines[lineIndex]) != "" {
			return "", nil, nil, armorCorrupt()
		}
	}

	data, err = base64.StdEncoding.DecodeString(body.String())
	if err != nil {
		return "", nil, nil, armorCorrupt()
	}
	if expectedCRC != nil {
		crc := armorCRC24(0xb704ce, data) & 0xffffff
		actual := []byte{byte(crc >> 16), byte(crc >> 8), byte(crc)}
		if !bytes.Equal(actual, expectedCRC) {
			return "", nil, nil, armorCorrupt()
		}
	}
	return blockType, headers, data, nil
}

func validArmorHeader(key, value string) bool {
	if key == "" {
		return false
	}
	for _, text := range []string{key, value} {
		for _, r := range text {
			if r < 0x20 || r > 0x7e {
				return false
			}
		}
	}
	return true
}

func armorCRC24(crc uint32, data []byte) uint32 {
	const polynomial = 0x1864cfb
	for _, b := range data {
		crc ^= uint32(b) << 16
		for range 8 {
			crc <<= 1
			if crc&0x1000000 != 0 {
				crc ^= polynomial
			}
		}
	}
	return crc
}

func armorCorrupt() error {
	return fmt.Errorf("openpgp: invalid data: armor invalid")
}
