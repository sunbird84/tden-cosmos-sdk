// © 2026 sunbird84
package crypto_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/cosmos-sdk/crypto"
)

func stripArmorCRCLine(armored string) (string, bool) {
	lines := strings.Split(armored, "\n")
	out := make([]string, 0, len(lines))
	removed := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "=") && len(trimmed) == 5 && !strings.HasPrefix(trimmed, "-----") {
			removed = true
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n"), removed
}

func tamperArmorCRCLine(armored string) (string, bool) {
	lines := strings.Split(armored, "\n")
	tampered := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "=") && len(trimmed) == 5 && !strings.HasPrefix(trimmed, "-----") {
			replacement := 'A'
			if trimmed[1] == 'A' {
				replacement = 'B'
			}
			lines[i] = "=" + string(replacement) + trimmed[2:]
			tampered = true
			break
		}
	}
	return strings.Join(lines, "\n"), tampered
}

func TestAudit20261226ArmorRequiresMandatoryCRC24(t *testing.T) {
	t.Run("non-empty payload with valid CRC succeeds", func(t *testing.T) {
		payload := []byte("tden-mandatory-crc24-check")
		armored := crypto.EncodeArmor("TEST BLOCK", map[string]string{"version": "1"}, payload)
		blockType, headers, decoded, err := crypto.DecodeArmor(armored)
		require.NoError(t, err)
		require.Equal(t, "TEST BLOCK", blockType)
		require.Equal(t, "1", headers["version"])
		require.Equal(t, payload, decoded)
	})

	t.Run("non-empty payload with stripped CRC line must fail", func(t *testing.T) {
		payload := []byte("tden-mandatory-crc24-check")
		armored := crypto.EncodeArmor("TEST BLOCK", nil, payload)
		stripped, removed := stripArmorCRCLine(armored)
		require.True(t, removed, "expected EncodeArmor to emit a CRC-24 line")

		_, _, _, err := crypto.DecodeArmor(stripped)
		require.Error(t, err, "DecodeArmor must reject non-empty armor block missing its =xxxx CRC-24 line")
	})

	t.Run("non-empty payload with tampered CRC line must fail", func(t *testing.T) {
		payload := []byte("tden-mandatory-crc24-check")
		armored := crypto.EncodeArmor("TEST BLOCK", nil, payload)
		tampered, ok := tamperArmorCRCLine(armored)
		require.True(t, ok)

		_, _, _, err := crypto.DecodeArmor(tampered)
		require.Error(t, err, "DecodeArmor must reject corrupted CRC-24 line")
	})

	t.Run("empty payload with valid CRC succeeds", func(t *testing.T) {
		armored := crypto.EncodeArmor("EMPTY BLOCK", nil, nil)
		blockType, _, decoded, err := crypto.DecodeArmor(armored)
		require.NoError(t, err)
		require.Equal(t, "EMPTY BLOCK", blockType)
		require.Empty(t, decoded)
	})

	t.Run("empty payload with stripped CRC line must fail", func(t *testing.T) {
		armored := crypto.EncodeArmor("EMPTY BLOCK", nil, nil)
		stripped, removed := stripArmorCRCLine(armored)
		require.True(t, removed)

		_, _, _, err := crypto.DecodeArmor(stripped)
		require.Error(t, err, "DecodeArmor must reject empty armor block missing its =xxxx CRC-24 line")
	})

	t.Run("handcrafted single-blank-line empty armor without CRC must fail", func(t *testing.T) {
		cases := []string{
			"-----BEGIN EMPTY BLOCK-----\n\n-----END EMPTY BLOCK-----",
			"-----BEGIN EMPTY BLOCK-----\nKey: Value\n\n-----END EMPTY BLOCK-----",
		}
		for _, raw := range cases {
			_, _, _, err := crypto.DecodeArmor(raw)
			require.Error(t, err, "DecodeArmor must reject empty block with no =xxxx CRC-24 line: %q", raw)
		}
	})
}

func TestAudit20261226GoVersionSubmodulesAndCI(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	require.True(t, ok)
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), ".."))

	// 1 & 2. Every go.mod across root, store, and all submodules must pin go 1.26.12 (zero go 1.26.11),
	// zero cometbft v0.40.0, and zero go-jose/v4 v4.1.4 (any module requiring go-jose/v4 must pin v4.1.9).
	goModCount := 0
	err := filepath.WalkDir(repoRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == ".gate" {
				return filepath.SkipDir
			}
			return nil
		}
		base := d.Name()
		if base != "go.mod" && base != "go.sum" {
			return nil
		}
		rel, err := filepath.Rel(repoRoot, p)
		require.NoError(t, err)
		raw, err := os.ReadFile(p)
		require.NoError(t, err)
		content := string(raw)
		require.NotContains(t, content, "github.com/cometbft/cometbft v0.40.0",
			"%s still references vulnerable cometbft v0.40.0", rel)
		require.NotContains(t, content, "github.com/go-jose/go-jose/v4 v4.1.4",
			"%s still references vulnerable go-jose/v4 v4.1.4", rel)
		if base == "go.mod" {
			goModCount++
			require.Contains(t, content, "go 1.26.12", "%s must declare go 1.26.12", rel)
			require.NotContains(t, content, "go 1.26.11", "%s must not keep stale go 1.26.11", rel)
			if strings.Contains(content, "github.com/cometbft/cometbft ") {
				require.Contains(t, content, "github.com/cometbft/cometbft v0.40.1",
					"%s must pin github.com/cometbft/cometbft v0.40.1", rel)
			}
			if strings.Contains(content, "github.com/go-jose/go-jose/v4 ") {
				require.Contains(t, content, "github.com/go-jose/go-jose/v4 v4.1.9",
					"%s must pin github.com/go-jose/go-jose/v4 v4.1.9", rel)
			}
		}
		return nil
	})
	require.NoError(t, err)
	require.GreaterOrEqual(t, goModCount, 23, "expected root, store, and all 21 submodule go.mod files")

	// 3. Public CI workflow must exist and enforce Go 1.26.12, zero cometbft v0.40.0, crypto/ante/store tests, and no || true.
	ciPath := filepath.Join(repoRoot, ".github", "workflows", "ci.yml")
	ciRaw, err := os.ReadFile(ciPath)
	require.NoError(t, err, ".github/workflows/ci.yml must exist")
	ciText := string(ciRaw)
	require.NotContains(t, ciText, "|| true", "ci.yml must not swallow failures with || true")
	require.Contains(t, ciText, "1.26.12", "ci.yml must pin Go 1.26.12")
	require.Contains(t, ciText, "cometbft v0.40.0", "ci.yml must guard against cometbft v0.40.0")
	require.Contains(t, ciText, "./crypto/...", "ci.yml must test ./crypto/...")
	require.Contains(t, ciText, "./x/auth/ante/...", "ci.yml must test ./x/auth/ante/...")
	require.Contains(t, ciText, "./cachekv/...", "ci.yml must test store/v2 packages")
	require.Contains(t, ciText, "./listenkv", "ci.yml must test store/v2 listenkv")
}
