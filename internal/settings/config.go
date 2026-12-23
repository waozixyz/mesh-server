// Package settings reads node configuration and limits from the environment and
// configuration files.
package settings

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"mesh/internal/netutil"
	"mesh/internal/protocol"
)

type Config struct {
	PayPal                          PayPal
	WaltPay                         WaltPay
	Addr                            string
	BaseURL                         string
	DBPath                          string
	AdminToken                      string
	ChallengeTTL                    time.Duration
	TokenTTL                        time.Duration
	TokenSecret                     []byte
	TokenSecretEphemeral            bool
	MaxBodyBytes                    int64
	EncryptedPayloadMaxReturn       int
	EncryptedPayloadMaxAccountBytes int64
	EncryptedPayloadRetention       time.Duration
	AccountStorageLimitBytes        int64
	TrashPurgeDays                  int
	StoragePlansEnabled             bool
	PremiumAliasesEnabled           bool
	AccountPasswords                bool
	DewGiftsEnabled                 bool
	UnlockTrialUntil                int64
	ShoveyIslandLaunchAt            int64
	NodeRegistryPublicKey           ed25519.PublicKey
	KnownNodes                      []protocol.NodePeer
	NodeSyncToken                   string
	NodeSyncInterval                time.Duration
	NodeSyncBatchLimit              int
	NodeIdentityKeyFile             string
	NodeIdentityPrivateKey          ed25519.PrivateKey
	NodeDisplayName                 string
	LANDiscovery                    bool
	NodeLANOnly                     bool
	NodeLANNetworks                 []string
	WaoziIssuerPublicKey            ed25519.PublicKey
	WaoziIssuerPrivateKey           ed25519.PrivateKey
	TokenProducts                   map[string]protocol.TokenProduct
	GooglePackageNames              map[string]bool
	GooglePackageApps               map[string]string
	GoogleServiceAccountJSON        string
	GoogleOAuthClientJSON           string
	GoogleSignInClientIDs           []string
	GoogleOAuthRefreshToken         string
	BitcoinBackend                  string
	BitcoinWalletPath               string
	BitcoinWalletRPCURL             string
	BitcoinWalletRPCUser            string
	BitcoinWalletRPCPassword        string
	BitcoinNetwork                  string
	BitcoinMinimumAtomicAmount      int64
	BitcoinConfirmationsRequired    int64
	BitcoinReconcileSeconds         int
	MoneroWalletRPCURL              string
	MoneroWalletRPCUser             string
	MoneroWalletRPCPassword         string
	MoneroNetwork                   string
	MoneroRateAtomicAmount          int64
	MoneroRateTokenUnits            int64
	MoneroMinimumAtomicAmount       int64
	MoneroConfirmationsRequired     int64
	TokenDirectPurchasesEnabled     bool
	ChatAPIKey                      string
	ChatAPIEndpoint                 string
	LumiBotToken                    string
	LumiWebhookSecret               string
	LumiOwnerID                     string
	LumiDeveloperToken              string
	LumiGroupID                     int64
	TelegramAccountsEnabled         bool
	TelegramStarsApps               map[string]bool
	TelegramStarsPrices             map[string]protocol.TelegramStarsPrice
	LumiCanvasURL                   string
	FeedbackToken                   string
	WhisperCLI                      string
	WhisperModel                    string
	ChatModel                       string
	LumiFeedbackVisionModel         string
	ChatDailyLimit                  int64
	ChatGlobalDailyLimit            int64
}

type NativeIntegerResult struct {
	Value int
	Error error
}

type WideIntegerResult struct {
	Value int64
	Error error
}

type fileResult struct {
	Value []byte
	Error error
}

type RandomResult struct {
	Count int
	Error error
}

func readFile(path string) fileResult {
	var result fileResult
	result.Value, result.Error = os.ReadFile(path)
	return result
}

func atoi(value string) NativeIntegerResult {
	var result NativeIntegerResult
	result.Value, result.Error = strconv.Atoi(value)
	return result
}

func configParseInt(value string, base int, bits int) WideIntegerResult {
	var result WideIntegerResult
	result.Value, result.Error = strconv.ParseInt(value, base, bits)
	return result
}

func decodeString(value string) fileResult {
	var result fileResult
	result.Value, result.Error = hex.DecodeString(value)
	return result
}

func readRandom(value []byte) RandomResult {
	var result RandomResult
	result.Count, result.Error = rand.Read(value)
	return result
}

func ConfigGetenv(key string) string {
	return ConfigEnvironmentGet(key)
}

func EnvString(key string, fallback string) string {
	value := ConfigGetenv(key)
	if value != "" {
		return value
	}
	return fallback
}

func EnvDurationSeconds(key string, fallback time.Duration) time.Duration {
	value := ConfigGetenv(key)
	if value != "" {
		seconds := atoi(value)
		if seconds.Error != nil {
			log.Fatalf("invalid %s: not an integer: %q", key, value)
		}
		if seconds.Value > 0 {
			return time.Duration((int64(seconds.Value) * 1000000000))
		}
	}
	return fallback
}

func EnvDurationDays(key string, fallback time.Duration) time.Duration {
	value := ConfigGetenv(key)
	if value != "" {
		days := atoi(value)
		if days.Error != nil {
			log.Fatalf("invalid %s: not an integer: %q", key, value)
		}
		if days.Value > 0 {
			return time.Duration(((int64(days.Value) * 24) * 3600000000000))
		}
	}
	return fallback
}

func EnvInt(key string, fallback int) int {
	value := ConfigGetenv(key)
	if value != "" {
		integer := atoi(value)
		if integer.Error != nil {
			log.Fatalf("invalid %s: not an integer: %q", key, value)
		}
		if integer.Value > 0 {
			return integer.Value
		}
	}
	return fallback
}

func EnvInt64(key string, fallback int64) int64 {
	value := ConfigGetenv(key)
	if value != "" {
		integer := configParseInt(value, 10, 64)
		if integer.Error != nil {
			log.Fatalf("invalid %s: not an integer: %q", key, value)
		}
		if integer.Value > 0 {
			return integer.Value
		}
	}
	return fallback
}

func EnvBytesHex(key string, fallback []byte) []byte {
	value := ConfigGetenv(key)
	if value != "" {
		decoded := decodeString(value)
		if decoded.Error != nil {
			log.Fatalf("invalid %s: not valid hex", key)
		}
		return decoded.Value
	}
	return fallback
}

func EnvStringOrFile(key string, fileKey string, fallback string) string {
	value := ConfigGetenv(key)
	if value != "" {
		return value
	}
	path := strings.TrimSpace(ConfigGetenv(fileKey))
	if path != "" {
		file := readFile(path)
		if file.Error == nil {
			return strings.TrimSpace(string(file.Value))
		}
		slog.Warn("failed to read config file", "env", fileKey, "path", path, "error", file.Error)
	}
	return fallback
}

func EnvBytesHexOrFile(key string, fileKey string, fallback []byte) []byte {
	value := ConfigGetenv(key)
	if value != "" {
		decoded := decodeString(strings.TrimSpace(value))
		if decoded.Error == nil {
			return decoded.Value
		}
	}
	fileValue := EnvStringOrFile("", fileKey, "")
	if fileValue != "" {
		decoded := decodeString(strings.TrimSpace(fileValue))
		if decoded.Error == nil {
			return decoded.Value
		}
	}
	return fallback
}

func configuredNodePrivateKey() ed25519.PrivateKey {
	raw := ConfigGetenv("MESH_NODE_IDENTITY_PRIVATE_KEY_HEX")
	if raw == "" {
		path := strings.TrimSpace(ConfigGetenv("MESH_NODE_IDENTITY_PRIVATE_KEY_HEX_FILE"))
		if path == "" {
			var absent ed25519.PrivateKey
			return absent
		}
		read := readFile(path)
		if read.Error != nil {
			log.Fatal("could not load the Mesh node identity: could not read MESH_NODE_IDENTITY_PRIVATE_KEY_HEX_FILE")
		}
		raw = string(read.Value)
	}
	decoded := decodeString(strings.TrimSpace(raw))
	if decoded.Error != nil || (len(decoded.Value) != 32 && len(decoded.Value) != 64) {
		log.Fatal("could not load the Mesh node identity: MESH_NODE_IDENTITY_PRIVATE_KEY_HEX must contain a 32-byte Ed25519 seed or 64-byte private key")
	}
	derived := ed25519.NewKeyFromSeed(decoded.Value[:][:32:32])
	if len(decoded.Value) == 64 {
		derivedBytes := []byte(derived)
		if !bytes.Equal(decoded.Value[:][32:64:64], derivedBytes[32:64:64]) {
			log.Fatal("could not load the Mesh node identity: configured Ed25519 node identity public key does not match its seed")
		}
	}
	return derived
}

func clientIDList(value string) []string {
	var result []string
	for _, part := range strings.Split(value, ",") {
		if id := strings.TrimSpace(part); id != "" {
			result = append(result, id)
		}
	}
	return result
}

func Load() Config { return ForCommand(true) }

func ForCommand(serving bool) Config {
	var empty []byte
	secret := EnvBytesHex("MESH_TOKEN_SECRET_HEX", empty)
	ephemeralSecret := false
	if serving && len(secret) < 32 {
		if !Bool(ConfigGetenv("MESH_ALLOW_EPHEMERAL_TOKEN_SECRET"),
			false) {
			log.Fatal("MESH_TOKEN_SECRET_HEX must be at least 32 bytes; set MESH_ALLOW_EPHEMERAL_TOKEN_SECRET=1 only for local development")
		}
		slog.Warn("MESH_TOKEN_SECRET_HEX is missing or too short; using an ephemeral token secret suitable only for local development")
		secret = make([]byte, 32)
		random := readRandom(secret)
		if random.Error != nil {
			panic(random.Error)
		}
		ephemeralSecret = true
	}
	nodeRegistryPublic := ed25519.PublicKey(EnvBytesHexOrFile("MESH_NODE_REGISTRY_PUBLIC_KEY_HEX", "MESH_NODE_REGISTRY_PUBLIC_KEY_HEX_FILE", empty))
	issuerPublic := EnvBytesHexOrFile("MESH_TOKEN_ISSUER_PUBLIC_KEY_HEX", "MESH_TOKEN_ISSUER_PUBLIC_KEY_HEX_FILE", empty)
	issuerPrivateBytes := EnvBytesHexOrFile("MESH_TOKEN_ISSUER_PRIVATE_KEY_HEX", "MESH_TOKEN_ISSUER_PRIVATE_KEY_HEX_FILE", empty)
	var issuerPrivate ed25519.PrivateKey
	if len(issuerPrivateBytes) == 32 {
		issuerPrivate = ed25519.NewKeyFromSeed(issuerPrivateBytes)
	} else if len(issuerPrivateBytes) == 64 {
		issuerPrivate = ed25519.PrivateKey(issuerPrivateBytes)
	}
	if len(issuerPrivate) == 64 && len(issuerPublic) == 0 {
		privateBytes := []byte(issuerPrivate)
		issuerPublic = make([]byte, 32)
		for index := int64(0); index <= 31; index++ {
			issuerPublic[index] = privateBytes[(index + 32)]
		}
	}
	baseURL := EnvString("MESH_BASE_URL", "https://api.example.com")
	nodePrivateKey := configuredNodePrivateKey()
	var result Config
	result.Addr = EnvString("MESH_ADDR", "127.0.0.1:8080")
	result.BaseURL = baseURL
	result.DBPath = EnvString("MESH_DB", "daochi.db")
	result.AdminToken = EnvStringOrFile("MESH_ADMIN_TOKEN", "MESH_ADMIN_TOKEN_FILE", "")
	result.ChallengeTTL = EnvDurationSeconds("MESH_CHALLENGE_TTL_SECONDS", time.Minute)
	result.TokenTTL = EnvDurationSeconds("MESH_TOKEN_TTL_SECONDS", time.Hour)
	result.TokenSecret = secret
	result.TokenSecretEphemeral = ephemeralSecret
	result.MaxBodyBytes = EnvInt64("MESH_MAX_BODY_BYTES", 1048576)
	result.EncryptedPayloadMaxReturn = EnvInt("MESH_ENCRYPTED_PAYLOAD_MAX_RETURN", 0)
	result.EncryptedPayloadMaxAccountBytes = EnvInt64("MESH_ENCRYPTED_PAYLOAD_MAX_ACCOUNT_BYTES", 0)
	result.EncryptedPayloadRetention = EnvDurationDays("MESH_ENCRYPTED_PAYLOAD_RETENTION_DAYS", time.Duration(0))
	result.AccountStorageLimitBytes = EnvInt64("MESH_ACCOUNT_STORAGE_LIMIT_BYTES", 0)
	purgeDays, err := strconv.Atoi(EnvString("MESH_TRASH_PURGE_DAYS", "30"))
	if err != nil || purgeDays < 0 || int64(purgeDays) > 9223372036854775807/86400 {
		log.Fatal("invalid MESH_TRASH_PURGE_DAYS")
	}
	result.TrashPurgeDays = purgeDays
	result.StoragePlansEnabled = Bool(EnvString("MESH_STORAGE_PLANS_ENABLED", ""),
		false)
	result.PremiumAliasesEnabled = Bool(EnvString("MESH_PREMIUM_ALIASES_ENABLED", ""),
		false)
	result.DewGiftsEnabled = Bool(EnvString("MESH_DEW_GIFTS_ENABLED", ""),
		false)
	result.AccountPasswords = Bool(EnvString("MESH_ACCOUNT_PASSWORDS", ""),
		true)
	result.UnlockTrialUntil = EnvInt64("MESH_UNLOCK_TRIAL_UNTIL", 0)
	result.ShoveyIslandLaunchAt = EnvInt64("MESH_SHOVEY_ISLAND_LAUNCH_AT", 0)
	result.NodeRegistryPublicKey = nodeRegistryPublic
	result.KnownNodes = Peers(EnvString("MESH_KNOWN_NODES", ""))
	result.NodeSyncToken = EnvString("MESH_NODE_SYNC_TOKEN", "")
	result.NodeSyncInterval = EnvDurationSeconds("MESH_NODE_SYNC_INTERVAL_SECONDS", time.Duration(0))
	result.NodeSyncBatchLimit = EnvInt("MESH_NODE_SYNC_BATCH_LIMIT", 500)
	result.NodeIdentityKeyFile = EnvString("MESH_NODE_IDENTITY_KEY_FILE", fmt.Sprintf("%s.node-key", EnvString("MESH_DB", "daochi.db")))
	result.NodeIdentityPrivateKey = nodePrivateKey
	result.NodeDisplayName = EnvString("MESH_NODE_NAME", "Mesh Node")
	result.LANDiscovery = Bool(ConfigGetenv("MESH_LAN_DISCOVERY"),
		true)
	result.NodeLANOnly = Bool(ConfigGetenv("MESH_LAN_ONLY"),
		false)
	result.NodeLANNetworks = netutil.ParseNetworks(ConfigGetenv("MESH_LAN_NETWORKS"))
	result.WaoziIssuerPublicKey = ed25519.PublicKey(issuerPublic)
	result.WaoziIssuerPrivateKey = issuerPrivate
	result.TokenProducts = Products(EnvString("MESH_TOKEN_PRODUCTS", ""))
	result.GooglePackageNames = SetsFromEnvironment(EnvString("MESH_GOOGLE_PACKAGE_NAMES", ""))
	result.GooglePackageApps = googleApps(EnvString("MESH_GOOGLE_PACKAGE_APPS", ""))
	result.GoogleServiceAccountJSON = EnvStringOrFile("MESH_GOOGLE_SERVICE_ACCOUNT_JSON", "MESH_GOOGLE_SERVICE_ACCOUNT_JSON_FILE", "")
	result.GoogleOAuthClientJSON = EnvStringOrFile("MESH_GOOGLE_OAUTH_CLIENT_JSON", "MESH_GOOGLE_OAUTH_CLIENT_JSON_FILE", "")
	result.GoogleSignInClientIDs = clientIDList(ConfigGetenv("MESH_GOOGLE_SIGNIN_CLIENT_IDS"))
	result.GoogleOAuthRefreshToken = EnvStringOrFile("MESH_GOOGLE_OAUTH_REFRESH_TOKEN", "MESH_GOOGLE_OAUTH_REFRESH_TOKEN_FILE", "")
	result.BitcoinBackend = EnvString("MESH_BITCOIN_BACKEND", "")
	result.BitcoinWalletPath = EnvString("MESH_BITCOIN_WALLET_PATH", "")
	result.BitcoinWalletRPCURL = EnvString("MESH_BITCOIN_WALLET_RPC_URL", "")
	result.BitcoinWalletRPCUser = EnvString("MESH_BITCOIN_WALLET_RPC_USER", "")
	result.BitcoinWalletRPCPassword = EnvStringOrFile("MESH_BITCOIN_WALLET_RPC_PASSWORD", "MESH_BITCOIN_WALLET_RPC_PASSWORD_FILE", "")
	result.BitcoinNetwork = EnvString("MESH_BITCOIN_NETWORK", "mainnet")
	result.BitcoinMinimumAtomicAmount = EnvInt64("MESH_BITCOIN_MINIMUM_ATOMIC_AMOUNT", 1)
	result.BitcoinConfirmationsRequired = EnvInt64("MESH_BITCOIN_CONFIRMATIONS_REQUIRED", 6)
	result.BitcoinReconcileSeconds = EnvInt("MESH_BITCOIN_RECONCILE_SECONDS", 60)
	result.MoneroWalletRPCURL = EnvString("MONERO_WALLET_RPC_URL", "")
	result.MoneroWalletRPCUser = EnvString("MONERO_WALLET_RPC_USER", "")
	result.MoneroWalletRPCPassword = EnvStringOrFile("MONERO_WALLET_RPC_PASSWORD", "MONERO_WALLET_RPC_PASSWORD_FILE", "")
	result.MoneroNetwork = EnvString("MONERO_NETWORK", "mainnet")
	result.MoneroRateAtomicAmount = EnvInt64("MONERO_RATE_ATOMIC_AMOUNT", 0)
	result.MoneroRateTokenUnits = EnvInt64("MONERO_RATE_TOKEN_UNITS", 0)
	result.MoneroMinimumAtomicAmount = EnvInt64("MONERO_MINIMUM_ATOMIC_AMOUNT", 1)
	result.MoneroConfirmationsRequired = EnvInt64("MONERO_CONFIRMATIONS_REQUIRED", 10)
	result.TokenDirectPurchasesEnabled = Bool(ConfigGetenv("MESH_TOKEN_DIRECT_PURCHASES_ENABLED"),
		false)
	result.ChatAPIKey = EnvStringOrFile("MESH_CHAT_API_KEY", "MESH_CHAT_API_KEY_FILE", "")
	result.ChatAPIEndpoint = EnvString("MESH_CHAT_ENDPOINT", "")
	result.FeedbackToken = EnvStringOrFile("MESH_FEEDBACK_TOKEN", "MESH_FEEDBACK_TOKEN_FILE", "")
	result.WhisperCLI = EnvString("MESH_WHISPER_CLI", "whisper-cli")
	result.WhisperModel = EnvString("MESH_WHISPER_MODEL", "")
	result.PayPal = payPalEnvironment()
	result.WaltPay = waltPayEnvironment()
	result.LumiBotToken = EnvStringOrFile("MESH_LUMI_BOT_TOKEN", "MESH_LUMI_BOT_TOKEN_FILE", "")
	result.LumiWebhookSecret = EnvStringOrFile("MESH_LUMI_WEBHOOK_SECRET", "MESH_LUMI_WEBHOOK_SECRET_FILE", "")
	result.LumiOwnerID = EnvString("MESH_LUMI_OWNER_ID", "")
	result.LumiDeveloperToken = EnvStringOrFile("MESH_LUMI_DEVELOPER_TOKEN", "MESH_LUMI_DEVELOPER_TOKEN_FILE", "")
	group := ConfigGetenv("MESH_LUMI_GROUP_ID")
	if group != "" {
		parsed := configParseInt(group, 10, 64)
		if parsed.Error != nil {
			log.Fatalf("invalid %s: not an integer: %q", "MESH_LUMI_GROUP_ID", group)
		}
		result.LumiGroupID = parsed.Value
	}
	result.TelegramAccountsEnabled = Bool(ConfigGetenv("MESH_TELEGRAM_ACCOUNTS_ENABLED"),
		false)
	result.TelegramStarsApps = SetsFromEnvironment(EnvString("MESH_TELEGRAM_STARS_APPS", ""))
	result.TelegramStarsPrices = StarsPrices(EnvString("MESH_TELEGRAM_STARS_PRICES", ""))
	result.LumiCanvasURL = EnvString("MESH_LUMI_CANVAS_URL", "https://inbe.waozi.xyz/build/telegram/index.html")
	result.ChatModel = EnvString("MESH_CHAT_MODEL", "glm-4.7-flash")
	result.LumiFeedbackVisionModel = EnvString("MESH_LUMI_FEEDBACK_VISION_MODEL", "")
	result.ChatDailyLimit = EnvInt64("MESH_CHAT_DAILY_LIMIT", 20)
	result.ChatGlobalDailyLimit = EnvInt64("MESH_CHAT_GLOBAL_DAILY_LIMIT", 1000)
	return result
}

func googleApps(raw string) map[string]string {
	result := make(map[string]string)
	for _, entry := range strings.Split(raw, ",") {
		parts := strings.Split(entry, "=")
		if len(parts) != 2 {
			continue
		}
		name, app := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		if name != "" && app != "" {
			result[name] = app
		}
	}
	return result
}

func GoogleApp(configuration Config, packageName string) string {
	configured := configuration.GooglePackageApps[packageName]
	if configured != "" {
		return configured
	}
	if packageName == "xyz.waozi.inbe" || packageName == "net.waozi.inbe" {
		return "inbe"
	}
	if packageName == "xyz.waozi.shovey" {
		return "shovey"
	}
	if packageName == "xyz.waozi.wurm" {
		return "wurm"
	}
	return ""
}
