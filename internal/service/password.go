package service

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	argon2MemoryKiB   uint32 = 64 * 1024
	argon2Iterations  uint32 = 3
	argon2Parallelism uint8  = 4
	argon2SaltLen            = 16
	argon2KeyLen      uint32 = 32
	phcPartCount             = 6
)

// PasswordHasher hashes plain-text passwords and verifies passwords against encoded hashes.
type PasswordHasher interface {
	Hash(password string) (string, error)
	Verify(password, encodedHash string) (bool, error)
}

// Argon2Hasher implements PasswordHasher using Argon2id with OWASP-recommended defaults.
type Argon2Hasher struct {
	memory      uint32
	iterations  uint32
	parallelism uint8
	saltLen     int
	keyLen      uint32
}

// NewArgon2Hasher constructs an Argon2Hasher with OWASP-standard cost parameters.
func NewArgon2Hasher() *Argon2Hasher {
	return &Argon2Hasher{
		memory:      argon2MemoryKiB,
		iterations:  argon2Iterations,
		parallelism: argon2Parallelism,
		saltLen:     argon2SaltLen,
		keyLen:      argon2KeyLen,
	}
}

// Hash derives a salted Argon2id key and encodes it in standard PHC string format.
func (h *Argon2Hasher) Hash(password string) (string, error) {
	if password == "" {
		return "", errors.New("password cannot be empty")
	}

	salt := make([]byte, h.saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}

	derived := argon2.IDKey([]byte(password), salt, h.iterations, h.memory, h.parallelism, h.keyLen)

	b64Salt := base64.RawStdEncoding.EncodeToString(salt)
	b64Hash := base64.RawStdEncoding.EncodeToString(derived)

	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, h.memory, h.iterations, h.parallelism, b64Salt, b64Hash,
	), nil
}

// Verify compares a plain-text password against a PHC-encoded Argon2id hash in constant time.
func (h *Argon2Hasher) Verify(password, encodedHash string) (bool, error) {
	if password == "" || encodedHash == "" {
		return false, nil
	}

	params, salt, expectedHash, err := parseArgon2PHC(encodedHash)
	if err != nil {
		return false, err
	}

	actualHash := argon2.IDKey(
		[]byte(password),
		salt,
		params.iterations,
		params.memory,
		params.parallelism,
		params.keyLen,
	)

	return subtle.ConstantTimeCompare(actualHash, expectedHash) == 1, nil
}

type argon2Params struct {
	memory      uint32
	iterations  uint32
	parallelism uint8
	keyLen      uint32
}

func parseArgon2PHC(encoded string) (argon2Params, []byte, []byte, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != phcPartCount || parts[0] != "" || parts[1] != "argon2id" {
		return argon2Params{}, nil, nil, errors.New("invalid argon2id hash format")
	}

	versionStr, ok := strings.CutPrefix(parts[2], "v=")
	if !ok {
		return argon2Params{}, nil, nil, errors.New("missing argon2 version")
	}
	version, err := strconv.Atoi(versionStr)
	if err != nil || version != argon2.Version {
		return argon2Params{}, nil, nil, errors.New("unsupported argon2 version")
	}

	params, err := parseCostParams(parts[3])
	if err != nil {
		return argon2Params{}, nil, nil, err
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) == 0 {
		return argon2Params{}, nil, nil, errors.New("invalid argon2 salt")
	}

	hash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(hash) == 0 || len(hash) > math.MaxUint32 {
		return argon2Params{}, nil, nil, errors.New("invalid argon2 digest")
	}
	params.keyLen = uint32(len(hash))

	return params, salt, hash, nil
}

func parseCostParams(raw string) (argon2Params, error) {
	var memoryVal, iterVal, parallelVal uint64
	var seenM, seenT, seenP bool

	for _, kv := range strings.Split(raw, ",") {
		k, v, found := strings.Cut(kv, "=")
		if !found {
			return argon2Params{}, errors.New("invalid argon2 parameter")
		}
		parsed, err := strconv.ParseUint(v, 10, 32)
		if err != nil || parsed == 0 {
			return argon2Params{}, errors.New("invalid argon2 parameter value")
		}
		switch k {
		case "m":
			memoryVal, seenM = parsed, true
		case "t":
			iterVal, seenT = parsed, true
		case "p":
			if parsed > math.MaxUint8 {
				return argon2Params{}, errors.New("argon2 parallelism out of range")
			}
			parallelVal, seenP = parsed, true
		default:
			return argon2Params{}, errors.New("unknown argon2 parameter")
		}
	}

	if !seenM || !seenT || !seenP {
		return argon2Params{}, errors.New("incomplete argon2 parameters")
	}

	return argon2Params{
		memory:      uint32(memoryVal),
		iterations:  uint32(iterVal),
		parallelism: uint8(parallelVal),
	}, nil
}
