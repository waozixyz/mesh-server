package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"log/slog"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Addr                            string
	BaseURL                         string
	DBPath                          string
	AdminToken                      string
	ChallengeTTL                    Duration
	TokenTTL                        Duration
	TokenSecret                     []byte
	TokenSecretEphemeral            bool
	MaxBodyBytes                    int64
	EncryptedPayloadMaxReturn       int
	EncryptedPayloadMaxAccountBytes int64
	EncryptedPayloadRetention       Duration
	AccountStorageLimitBytes        int64
	TrashPurgeDays                  int
	StoragePlansEnabled             bool
	PremiumAliasesEnabled           bool
	DewGiftsEnabled                 bool
	UnlockTrialUntil                int64
	ShoveyIslandLaunchAt            int64
	NodeRegistryPublicKey           Ed25519PublicKey
	KnownNodes                      []NodePeer
	NodeSyncToken                   string
	NodeSyncInterval                Duration
	NodeSyncBatchLimit              int
	NodeIdentityKeyFile             string
	NodeIdentityPrivateKey          PrivateKey
	NodeDisplayName                 string
	LANDiscovery                    bool
	NodeLANOnly                     bool
	NodeLANNetworks                 []string
	WaoziIssuerPublicKey            Ed25519PublicKey
	WaoziIssuerPrivateKey           PrivateKey
	TokenProducts                   map[string]TokenProduct
	GooglePackageNames              map[string]bool
	GooglePackageApps               map[string]string
	GoogleServiceAccountJSON        string
	GoogleOAuthClientJSON           string
	GoogleSignInClientIDs           []string
	GoogleOAuthRefreshToken         string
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
	TelegramStarsPrices             map[string]TelegramStarsPrice
	LumiCanvasURL                   string
	FeedbackToken                   string
	ChatModel                       string
	ChatDailyLimit                  int64
	ChatGlobalDailyLimit            int64
}

type NativeIntegerResult struct {
	Value int
	Error Error
}

type WideIntegerResult struct {
	Value int64
	Error Error
}

type configFileResult struct {
	Value []byte
	Error Error
}

type RandomResult struct {
	Count int
	Error Error
}

func configReadFile(Path string) configFileResult {
	var result configFileResult
	result.Value, result.Error = os.ReadFile(Path)
	return result
}

func configAtoi(Value string) NativeIntegerResult {
	var result NativeIntegerResult
	result.Value, result.Error = strconv.Atoi(Value)
	return result
}

func configParseInt(Value string, Base int, Bits int) WideIntegerResult {
	var result WideIntegerResult
	result.Value, result.Error = strconv.ParseInt(Value, Base, Bits)
	return result
}

func configDecodeString(Value string) configFileResult {
	var result configFileResult
	result.Value, result.Error = hex.DecodeString(Value)
	return result
}

func configReadRandom(Value []byte) RandomResult {
	var result RandomResult
	result.Count, result.Error = rand.Read(Value)
	return result
}

func configGetenv(key string) string {
	return configEnvironmentGet(key)
}

func configEnvString(key string, fallback string) string {
	value := configGetenv(key)
	if value != "" {
		return value
	}
	return fallback
}

func configEnvDurationSeconds(key string, fallback Duration) Duration {
	value := configGetenv(key)
	if value != "" {
		seconds := configAtoi(value)
		if seconds.Error != nil {
			log.Fatalf("invalid %s: not an integer: %q", key, value)
		}
		if seconds.Value > 0 {
			return Duration((int64(seconds.Value) * 1000000000))
		}
	}
	return fallback
}

func configEnvDurationDays(key string, fallback Duration) Duration {
	value := configGetenv(key)
	if value != "" {
		days := configAtoi(value)
		if days.Error != nil {
			log.Fatalf("invalid %s: not an integer: %q", key, value)
		}
		if days.Value > 0 {
			return Duration(((int64(days.Value) * 24) * 3600000000000))
		}
	}
	return fallback
}

func configEnvInt(key string, fallback int) int {
	value := configGetenv(key)
	if value != "" {
		integer := configAtoi(value)
		if integer.Error != nil {
			log.Fatalf("invalid %s: not an integer: %q", key, value)
		}
		if integer.Value > 0 {
			return integer.Value
		}
	}
	return fallback
}

func configEnvInt64(key string, fallback int64) int64 {
	value := configGetenv(key)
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

func configEnvBytesHex(key string, fallback []byte) []byte {
	value := configGetenv(key)
	if value != "" {
		decoded := configDecodeString(value)
		if decoded.Error != nil {
			log.Fatalf("invalid %s: not valid hex", key)
		}
		return decoded.Value
	}
	return fallback
}

func configEnvStringOrFile(key string, fileKey string, fallback string) string {
	value := configGetenv(key)
	if value != "" {
		return value
	}
	path := strings.TrimSpace(configGetenv(fileKey))
	if path != "" {
		file := configReadFile(path)
		if file.Error == nil {
			return strings.TrimSpace(string(file.Value))
		}
		slog.Warn("failed to read config file", "env", fileKey, "path", path, "error", file.Error)
	}
	return fallback
}

func configEnvBytesHexOrFile(key string, fileKey string, fallback []byte) []byte {
	value := configGetenv(key)
	if value != "" {
		decoded := configDecodeString(strings.TrimSpace(value))
		if decoded.Error == nil {
			return decoded.Value
		}
	}
	fileValue := configEnvStringOrFile("", fileKey, "")
	if fileValue != "" {
		decoded := configDecodeString(strings.TrimSpace(fileValue))
		if decoded.Error == nil {
			return decoded.Value
		}
	}
	return fallback
}

func configConfiguredNodePrivateKey() PrivateKey {
	raw := configGetenv("MESH_NODE_IDENTITY_PRIVATE_KEY_HEX")
	if raw == "" {
		path := strings.TrimSpace(configGetenv("MESH_NODE_IDENTITY_PRIVATE_KEY_HEX_FILE"))
		if path == "" {
			var absent PrivateKey
			return absent
		}
		read := configReadFile(path)
		if read.Error != nil {
			log.Fatal("could not load the Mesh node identity: could not read MESH_NODE_IDENTITY_PRIVATE_KEY_HEX_FILE")
		}
		raw = string(read.Value)
	}
	decoded := configDecodeString(strings.TrimSpace(raw))
	if decoded.Error != nil || (len(decoded.Value) != 32 && len(decoded.Value) != 64) {
		log.Fatal("could not load the Mesh node identity: MESH_NODE_IDENTITY_PRIVATE_KEY_HEX must contain a 32-byte Ed25519 seed or 64-byte private key")
	}
	value_0 := decoded.Value[:]
	derived := ed25519NewKeyFromSeed(value_0[:32:32])
	if len(decoded.Value) == 64 {
		derivedBytes := []byte(derived)
		value_1 := decoded.Value[:]
		if !bytes.Equal(value_1[32:64:64], derivedBytes[32:64:64]) {
			log.Fatal("could not load the Mesh node identity: configured Ed25519 node identity public key does not match its seed")
		}
	}
	return derived
}

func configClientIDList(value string) []string {
	var result []string
	for _, part := range strings.Split(value, ",") {
		if id := strings.TrimSpace(part); id != "" {
			result = append(result, id)
		}
	}
	return result
}

func configLoad() Config { return configForCommand(true) }

func configForCommand(serving bool) Config {
	var empty []byte
	secret := configEnvBytesHex("MESH_TOKEN_SECRET_HEX", empty)
	ephemeralSecret := false
	if serving && len(secret) < 32 {
		if !configValuesBool(configGetenv("MESH_ALLOW_EPHEMERAL_TOKEN_SECRET"),
			false) {
			log.Fatal("MESH_TOKEN_SECRET_HEX must be at least 32 bytes; set MESH_ALLOW_EPHEMERAL_TOKEN_SECRET=1 only for local development")
		}
		slog.Warn("MESH_TOKEN_SECRET_HEX is missing or too short; using an ephemeral token secret suitable only for local development")
		secret = make([]byte, 32)
		random := configReadRandom(secret)
		if random.Error != nil {
			panic(random.Error)
		}
		ephemeralSecret = true
	}
	nodeRegistryPublic := Ed25519PublicKey(configEnvBytesHexOrFile("MESH_NODE_REGISTRY_PUBLIC_KEY_HEX", "MESH_NODE_REGISTRY_PUBLIC_KEY_HEX_FILE", empty))
	issuerPublic := configEnvBytesHexOrFile("MESH_TOKEN_ISSUER_PUBLIC_KEY_HEX", "MESH_TOKEN_ISSUER_PUBLIC_KEY_HEX_FILE", empty)
	issuerPrivateBytes := configEnvBytesHexOrFile("MESH_TOKEN_ISSUER_PRIVATE_KEY_HEX", "MESH_TOKEN_ISSUER_PRIVATE_KEY_HEX_FILE", empty)
	var issuerPrivate PrivateKey
	if len(issuerPrivateBytes) == 32 {
		issuerPrivate = ed25519NewKeyFromSeed(issuerPrivateBytes)
	} else if len(issuerPrivateBytes) == 64 {
		issuerPrivate = PrivateKey(issuerPrivateBytes)
	}
	if len(issuerPrivate) == 64 && len(issuerPublic) == 0 {
		privateBytes := []byte(issuerPrivate)
		issuerPublic = make([]byte, 32)
		for index := int64(0); index <= 31; index++ {
			issuerPublic[index] = privateBytes[(index + 32)]
		}
	}
	baseURL := configEnvString("MESH_BASE_URL", "https://api.example.com")
	nodePrivateKey := configConfiguredNodePrivateKey()
	var result Config
	result.Addr = configEnvString("MESH_ADDR", "127.0.0.1:8080")
	result.BaseURL = baseURL
	result.DBPath = configEnvString("MESH_DB", "daochi.db")
	result.AdminToken = configEnvStringOrFile("MESH_ADMIN_TOKEN", "MESH_ADMIN_TOKEN_FILE", "")
	result.ChallengeTTL = configEnvDurationSeconds("MESH_CHALLENGE_TTL_SECONDS", Duration(60000000000))
	result.TokenTTL = configEnvDurationSeconds("MESH_TOKEN_TTL_SECONDS", Duration(3600000000000))
	result.TokenSecret = secret
	result.TokenSecretEphemeral = ephemeralSecret
	result.MaxBodyBytes = configEnvInt64("MESH_MAX_BODY_BYTES", 1048576)
	result.EncryptedPayloadMaxReturn = configEnvInt("MESH_ENCRYPTED_PAYLOAD_MAX_RETURN", 0)
	result.EncryptedPayloadMaxAccountBytes = configEnvInt64("MESH_ENCRYPTED_PAYLOAD_MAX_ACCOUNT_BYTES", 0)
	result.EncryptedPayloadRetention = configEnvDurationDays("MESH_ENCRYPTED_PAYLOAD_RETENTION_DAYS", Duration(0))
	result.AccountStorageLimitBytes = configEnvInt64("MESH_ACCOUNT_STORAGE_LIMIT_BYTES", 0)
	purgeDays, err := strconv.Atoi(configEnvString("MESH_TRASH_PURGE_DAYS", "30"))
	if err != nil || purgeDays < 0 || int64(purgeDays) > 9223372036854775807/86400 {
		log.Fatal("invalid MESH_TRASH_PURGE_DAYS")
	}
	result.TrashPurgeDays = purgeDays
	result.StoragePlansEnabled = configValuesBool(configEnvString("MESH_STORAGE_PLANS_ENABLED", ""),
		false)
	result.PremiumAliasesEnabled = configValuesBool(configEnvString("MESH_PREMIUM_ALIASES_ENABLED", ""),
		false)
	result.DewGiftsEnabled = configValuesBool(configEnvString("MESH_DEW_GIFTS_ENABLED", ""),
		false)
	result.UnlockTrialUntil = configEnvInt64("MESH_UNLOCK_TRIAL_UNTIL", 0)
	result.ShoveyIslandLaunchAt = configEnvInt64("MESH_SHOVEY_ISLAND_LAUNCH_AT", 0)
	result.NodeRegistryPublicKey = nodeRegistryPublic
	result.KnownNodes = configValuesPeers(configEnvString("MESH_KNOWN_NODES", ""))
	result.NodeSyncToken = configEnvString("MESH_NODE_SYNC_TOKEN", "")
	result.NodeSyncInterval = configEnvDurationSeconds("MESH_NODE_SYNC_INTERVAL_SECONDS", Duration(0))
	result.NodeSyncBatchLimit = configEnvInt("MESH_NODE_SYNC_BATCH_LIMIT", 500)
	result.NodeIdentityKeyFile = configEnvString("MESH_NODE_IDENTITY_KEY_FILE", fmt.Sprintf("%s.node-key", configEnvString("MESH_DB", "daochi.db")))
	result.NodeIdentityPrivateKey = nodePrivateKey
	result.NodeDisplayName = configEnvString("MESH_NODE_NAME", "Mesh Node")
	result.LANDiscovery = configValuesBool(configGetenv("MESH_LAN_DISCOVERY"),
		true)
	result.NodeLANOnly = configValuesBool(configGetenv("MESH_LAN_ONLY"),
		false)
	result.NodeLANNetworks = networkScopeParseNetworks(configGetenv("MESH_LAN_NETWORKS"))
	result.WaoziIssuerPublicKey = Ed25519PublicKey(issuerPublic)
	result.WaoziIssuerPrivateKey = issuerPrivate
	result.TokenProducts = configValuesProducts(configEnvString("MESH_TOKEN_PRODUCTS", ""))
	result.GooglePackageNames = setsFromEnvironment(configEnvString("MESH_GOOGLE_PACKAGE_NAMES", ""))
	result.GooglePackageApps = configGoogleApps(configEnvString("MESH_GOOGLE_PACKAGE_APPS", ""))
	result.GoogleServiceAccountJSON = configEnvStringOrFile("MESH_GOOGLE_SERVICE_ACCOUNT_JSON", "MESH_GOOGLE_SERVICE_ACCOUNT_JSON_FILE", "")
	result.GoogleOAuthClientJSON = configEnvStringOrFile("MESH_GOOGLE_OAUTH_CLIENT_JSON", "MESH_GOOGLE_OAUTH_CLIENT_JSON_FILE", "")
	result.GoogleSignInClientIDs = configClientIDList(configGetenv("MESH_GOOGLE_SIGNIN_CLIENT_IDS"))
	result.GoogleOAuthRefreshToken = configEnvStringOrFile("MESH_GOOGLE_OAUTH_REFRESH_TOKEN", "MESH_GOOGLE_OAUTH_REFRESH_TOKEN_FILE", "")
	result.MoneroWalletRPCURL = configEnvString("MONERO_WALLET_RPC_URL", "")
	result.MoneroWalletRPCUser = configEnvString("MONERO_WALLET_RPC_USER", "")
	result.MoneroWalletRPCPassword = configEnvStringOrFile("MONERO_WALLET_RPC_PASSWORD", "MONERO_WALLET_RPC_PASSWORD_FILE", "")
	result.MoneroNetwork = configEnvString("MONERO_NETWORK", "mainnet")
	result.MoneroRateAtomicAmount = configEnvInt64("MONERO_RATE_ATOMIC_AMOUNT", 0)
	result.MoneroRateTokenUnits = configEnvInt64("MONERO_RATE_TOKEN_UNITS", 0)
	result.MoneroMinimumAtomicAmount = configEnvInt64("MONERO_MINIMUM_ATOMIC_AMOUNT", 1)
	result.MoneroConfirmationsRequired = configEnvInt64("MONERO_CONFIRMATIONS_REQUIRED", 10)
	result.TokenDirectPurchasesEnabled = configValuesBool(configGetenv("MESH_TOKEN_DIRECT_PURCHASES_ENABLED"),
		false)
	result.ChatAPIKey = configEnvStringOrFile("MESH_CHAT_API_KEY", "MESH_CHAT_API_KEY_FILE", "")
	result.ChatAPIEndpoint = configEnvString("MESH_CHAT_ENDPOINT", "")
	result.FeedbackToken = configEnvStringOrFile("MESH_FEEDBACK_TOKEN", "MESH_FEEDBACK_TOKEN_FILE", "")
	result.LumiBotToken = configEnvStringOrFile("MESH_LUMI_BOT_TOKEN", "MESH_LUMI_BOT_TOKEN_FILE", "")
	result.LumiWebhookSecret = configEnvStringOrFile("MESH_LUMI_WEBHOOK_SECRET", "MESH_LUMI_WEBHOOK_SECRET_FILE", "")
	result.LumiOwnerID = configEnvString("MESH_LUMI_OWNER_ID", "")
	result.LumiDeveloperToken = configEnvStringOrFile("MESH_LUMI_DEVELOPER_TOKEN", "MESH_LUMI_DEVELOPER_TOKEN_FILE", "")
	group := configGetenv("MESH_LUMI_GROUP_ID")
	if group != "" {
		parsed := configParseInt(group, 10, 64)
		if parsed.Error != nil {
			log.Fatalf("invalid %s: not an integer: %q", "MESH_LUMI_GROUP_ID", group)
		}
		result.LumiGroupID = parsed.Value
	}
	result.TelegramAccountsEnabled = configValuesBool(configGetenv("MESH_TELEGRAM_ACCOUNTS_ENABLED"),
		false)
	result.TelegramStarsApps = setsFromEnvironment(configEnvString("MESH_TELEGRAM_STARS_APPS", ""))
	result.TelegramStarsPrices = configValuesStarsPrices(configEnvString("MESH_TELEGRAM_STARS_PRICES", ""))
	result.LumiCanvasURL = configEnvString("MESH_LUMI_CANVAS_URL", "https://inbe.waozi.xyz/build/telegram/index.html")
	result.ChatModel = configEnvString("MESH_CHAT_MODEL", "glm-4.7-flash")
	result.ChatDailyLimit = configEnvInt64("MESH_CHAT_DAILY_LIMIT", 20)
	result.ChatGlobalDailyLimit = configEnvInt64("MESH_CHAT_GLOBAL_DAILY_LIMIT", 1000)
	return result
}

func configGoogleApps(raw string) map[string]string {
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

func configGoogleApp(configuration Config, packageName string) string {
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
