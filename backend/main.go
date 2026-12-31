package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"math/rand"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/sebastiansucker/mAIrchen/backend/pkg/config"
	"github.com/sebastiansucker/mAIrchen/backend/pkg/prompt"
	"github.com/sebastiansucker/mAIrchen/backend/pkg/story"
)

// Configuration
var (
	RateLimitPerIP   int
	RateLimitWindow  time.Duration
	GlobalDailyLimit int
	MaxStoryLength   int
	MaxDailyCost     float64
	// CostPerRequest is reserved per admitted request until the real cost is known
	CostPerRequest float64
	// CostPer1KTokens overrides the per-provider EUR/1000-token estimate;
	// negative means unset.
	CostPer1KTokens = -1.0
	AllowedOrigins  []string
	MaxFieldLength  = 200
	// heartbeatInterval must stay below the 60s idle timeout proxies commonly use.
	heartbeatInterval = 15 * time.Second
	appConfig         *config.Config
	storyGenerator    *story.Generator
)

// tokensPerRequest is what a long story costs (prompt included). Aborted
// requests are charged this estimate, so it must not be too low.
const tokensPerRequest = 8000.0

// maxGenerationTime ends requests whose provider hangs: with heartbeats, the
// Nginx idle timeout no longer does.
const maxGenerationTime = 10 * time.Minute

// Rate limiting storage
var (
	requestHistory     = make(map[string][]time.Time)
	storiesInProgress  = make(map[string]int)
	globalRequestCount = struct {
		count     int
		resetTime time.Time
	}{count: 0, resetTime: time.Now().Add(24 * time.Hour)}
	dailyCost = struct {
		cost      float64
		resetTime time.Time
	}{cost: 0.0, resetTime: time.Now().Add(24 * time.Hour)}
	rateLimitLock sync.Mutex
)

// Streaming response events, written as newline-delimited JSON while the
// story is generated.
type streamTitleEvent struct {
	Type  string `json:"type"`
	Title string `json:"title"`
}

type streamChunkEvent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type streamDoneEvent struct {
	Type            string                 `json:"type"`
	Grundwortschatz []string               `json:"grundwortschatz"`
	TokensUsed      int                    `json:"tokens_used"`
	Parameters      map[string]interface{} `json:"parameters"`
}

type streamErrorEvent struct {
	Type   string `json:"type"`
	Detail string `json:"detail"`
}

type RandomSuggestionsResponse struct {
	Thema         string `json:"thema"`
	PersonenTiere string `json:"personen_tiere"`
	Ort           string `json:"ort"`
	Stimmung      string `json:"stimmung"`
	Stil          string `json:"stil"`
}

type StatsResponse struct {
	GlobalRequestsToday int     `json:"global_requests_today"`
	GlobalLimit         int     `json:"global_limit"`
	EstimatedCostToday  float64 `json:"estimated_cost_today"`
	DailyBudget         float64 `json:"daily_budget"`
	BudgetRemaining     float64 `json:"budget_remaining"`
	RateLimitPerIP      int     `json:"rate_limit_per_ip"`
	ActiveIPs           int     `json:"active_ips"`
}

var suggestions = struct {
	Themen        []string
	PersonenTiere []string
	Orte          []string
	Stimmungen    []string
	Stile         []string
}{
	Themen: []string{
		"Freundschaft", "Abenteuer", "Zauber", "Tiere im Wald",
		"Eine Reise", "Ein Geheimnis", "Mut", "Hilfsbereitschaft", "Weihnachten", "Sommerferien", "Ein verlorener Schatz", "Magische Welten",
		"Die vier Jahreszeiten", "Ein besonderes Fest", "Die Kraft der Fantasie",
	},
	PersonenTiere: []string{
		"Ein kleiner Hase namens Erwin, ein Hund namens Bruno", "Eine mutige Prinzessin namens Helena", "Ein frecher Fuchs namens Felix",
		"Eine weise Eule", "Eine tapfere Ritterin namens Hannelore", "Ein tapferer Ritter namens Siegfried",
		"Ein neugieriges Eichhörnchen", "Ein kleines Mädchen namens Juna", "Ein junger Drache",
		"Eine störrische Fee", "Der fröhliche Bär Klaus", "Ein kluger Junge", "Eine singende Nachtigall",
	},
	Orte: []string{
		"im Wald", "am See", "in einem Schloss", "auf einem Bauernhof",
		"in einem verzauberten Garten", "in den Bergen", "am Meer", "in einem Dorf", "im Zauberwald",
	},
	Stimmungen: []string{
		"fröhlich", "spannend", "mysteriös", "lustig",
		"abenteuerlich", "gemütlich", "aufregend", "herzlich",
	},
	Stile: []string{
		"Michael Ende", "Marc-Uwe Kling", "Astrid Lindgren", "Janosch",
		"Cornelia Funke", "Märchen", "Fabel", "Moderne Kindergeschichte",
	},
}

func init() {
	// JSON lines carry a level that Loki understands; monitoring/ evaluates them.
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	// Load configuration
	appConfig = config.LoadConfig()
	storyGenerator = story.NewGenerator(appConfig)

	// Load configuration from environment
	RateLimitPerIP = getEnvInt("RATE_LIMIT_PER_IP", 10)
	RateLimitWindow = time.Hour
	GlobalDailyLimit = getEnvInt("GLOBAL_DAILY_LIMIT", 1000)
	MaxStoryLength = getEnvInt("MAX_STORY_LENGTH", 15)
	MaxDailyCost = getEnvFloat("MAX_DAILY_COST", 5.0)
	CostPer1KTokens = getEnvFloat("COST_PER_1K_TOKENS", -1)
	CostPerRequest = tokensPerRequest / 1000 * costPer1KTokens(appConfig.AIProvider)

	originsStr := getEnv("ALLOWED_ORIGINS", "http://localhost,http://localhost:80,http://localhost:8080")
	AllowedOrigins = make([]string, 0)
	for _, o := range strings.Split(originsStr, ",") {
		AllowedOrigins = append(AllowedOrigins, strings.TrimSpace(o))
	}

	slog.Info("Backend startet", "provider", appConfig.AIProvider, "modell", appConfig.DefaultModel, "base_url", appConfig.OpenAIBaseURL)
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

// Invalid numbers abort startup: falling back silently would replace a budget
// written as "2,50" with the higher default.
func getEnvInt(key string, defaultValue int) int {
	value := os.Getenv(key)
	if value == "" {
		return defaultValue
	}
	intVal, err := strconv.Atoi(value)
	if err != nil {
		panic(fmt.Sprintf("invalid %s %q, use a whole number like 10", key, value))
	}
	return intVal
}

func getEnvFloat(key string, defaultValue float64) float64 {
	value := os.Getenv(key)
	if value == "" {
		return defaultValue
	}
	floatVal, err := strconv.ParseFloat(value, 64)
	if err != nil {
		panic(fmt.Sprintf("invalid %s %q, use a number with a decimal point like 2.50", key, value))
	}
	return floatVal
}

func getClientIP(c *gin.Context) string {
	// Nginx always overwrites X-Real-IP with the actual connecting address
	// ($remote_addr), so unlike X-Forwarded-For it cannot be spoofed by a
	// client to bypass per-IP rate limiting.
	ip := c.ClientIP()
	if realIP := c.GetHeader("X-Real-IP"); realIP != "" {
		ip = strings.TrimSpace(realIP)
	}
	// One IPv6 connection usually owns a whole /64, so rate-limit the /64
	// instead of single addresses that a client can rotate freely.
	if parsed := net.ParseIP(ip); parsed != nil && parsed.To4() == nil {
		return parsed.Mask(net.CIDRMask(64, 128)).String() + "/64"
	}
	return ip
}

func checkRateLimit(ip string) (bool, string) {
	rateLimitLock.Lock()
	defer rateLimitLock.Unlock()

	now := time.Now()

	// Reset global counter daily
	if now.After(globalRequestCount.resetTime) {
		globalRequestCount.count = 0
		globalRequestCount.resetTime = now.Add(24 * time.Hour)
	}

	// Reset daily cost
	if now.After(dailyCost.resetTime) {
		dailyCost.cost = 0.0
		dailyCost.resetTime = now.Add(24 * time.Hour)
	}

	// Check daily budget
	if dailyCost.cost >= MaxDailyCost {
		hoursUntilReset := int(math.Ceil(time.Until(dailyCost.resetTime).Hours()))
		return false, fmt.Sprintf("Tägliches Budget erreicht. Service pausiert für ~%dh.", hoursUntilReset)
	}

	// Check global limit
	if globalRequestCount.count >= GlobalDailyLimit {
		hoursUntilReset := int(math.Ceil(time.Until(globalRequestCount.resetTime).Hours()))
		return false, fmt.Sprintf("Tägliches Anfrage-Limit erreicht. Bitte in ~%dh erneut versuchen.", hoursUntilReset)
	}

	// Clean old requests for this IP
	cutoffTime := now.Add(-RateLimitWindow)
	var validRequests []time.Time
	for _, ts := range requestHistory[ip] {
		if ts.After(cutoffTime) {
			validRequests = append(validRequests, ts)
		}
	}
	if len(validRequests) == 0 {
		delete(requestHistory, ip)
	} else {
		requestHistory[ip] = validRequests
	}

	// Check IP-specific limit
	if len(requestHistory[ip]) >= RateLimitPerIP {
		oldestExpires := requestHistory[ip][0].Add(RateLimitWindow)
		minutesUntilExpires := int(math.Ceil(time.Until(oldestExpires).Minutes()))
		return false, fmt.Sprintf("Zu viele Anfragen. Bitte warte ~%d Minuten.", minutesUntilExpires)
	}

	// Allow request
	requestHistory[ip] = append(requestHistory[ip], now)
	globalRequestCount.count++
	dailyCost.cost += CostPerRequest

	return true, ""
}

// maxStoriesAtOnce is how many stories one IP may have in the making. More than
// one, because a family or a class shares an IP.
const maxStoriesAtOnce = 3

// acquireStorySlot keeps one visitor from occupying the model with a burst of
// parallel requests. Every success needs a releaseStorySlot.
func acquireStorySlot(ip string) (bool, string) {
	rateLimitLock.Lock()
	defer rateLimitLock.Unlock()

	if storiesInProgress[ip] >= maxStoriesAtOnce {
		return false, "Es werden schon mehrere Geschichten für dich geschrieben. Bitte warte, bis eine fertig ist."
	}
	storiesInProgress[ip]++
	return true, ""
}

func releaseStorySlot(ip string) {
	rateLimitLock.Lock()
	defer rateLimitLock.Unlock()

	if storiesInProgress[ip]--; storiesInProgress[ip] <= 0 {
		delete(storiesInProgress, ip)
	}
}

// cleanupStaleIPs removes IPs from requestHistory that have no requests left
// within the rate limit window, so IPs that never come back don't
// accumulate in memory forever.
func cleanupStaleIPs() {
	rateLimitLock.Lock()
	defer rateLimitLock.Unlock()

	cutoffTime := time.Now().Add(-RateLimitWindow)
	for ip, timestamps := range requestHistory {
		hasRecent := false
		for _, ts := range timestamps {
			if ts.After(cutoffTime) {
				hasRecent = true
				break
			}
		}
		if !hasRecent {
			delete(requestHistory, ip)
		}
	}
}

func main() {
	gin.SetMode(gin.ReleaseMode)

	r := setupRouter()

	go func() {
		ticker := time.NewTicker(RateLimitWindow)
		defer ticker.Stop()
		for range ticker.C {
			cleanupStaleIPs()
		}
	}()

	port := getEnv("PORT", "8000")
	// Loopback only: Nginx is the sole entry point and sets X-Real-IP.
	if err := r.Run("127.0.0.1:" + port); err != nil {
		slog.Error("Server beendet", "grund", err.Error())
		os.Exit(1)
	}
}

// setupRouter builds the fully configured engine. main() and the tests share
// it so the tests exercise the same middleware and proxy settings as
// production.
func setupRouter() *gin.Engine {
	// No gin.Default(): its access log would only repeat the health checks.
	r := gin.New()
	r.Use(gin.Recovery())

	// Gin trusts X-Forwarded-For from private-range peers by default, and
	// nginx appends the client-supplied header to it. Trusting no proxies
	// makes c.ClientIP() report the real peer address, so the fallback in
	// getClientIP stays sound even if X-Real-IP ever goes missing.
	if err := r.SetTrustedProxies(nil); err != nil {
		slog.Error("Trusted Proxies nicht konfigurierbar", "grund", err.Error())
		os.Exit(1)
	}

	// CORS middleware
	corsConfig := cors.DefaultConfig()
	corsConfig.AllowOrigins = AllowedOrigins
	corsConfig.AllowCredentials = true
	corsConfig.AllowMethods = []string{"GET", "POST"}
	corsConfig.AllowHeaders = []string{"Content-Type"}
	r.Use(cors.New(corsConfig))

	// Routes
	r.GET("/", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"message":     "mAIrchen API - Märchen für Kinder",
			"ai_provider": appConfig.AIProvider,
			"model":       appConfig.DefaultModel,
		})
	})

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "healthy"})
	})

	r.GET("/api/random", handleRandomSuggestions)
	r.GET("/api/stats", handleStats)
	r.POST("/api/generate-story", handleGenerateStory)

	return r
}

func handleRandomSuggestions(c *gin.Context) {
	c.JSON(http.StatusOK, RandomSuggestionsResponse{
		Thema:         suggestions.Themen[rand.Intn(len(suggestions.Themen))],
		PersonenTiere: suggestions.PersonenTiere[rand.Intn(len(suggestions.PersonenTiere))],
		Ort:           suggestions.Orte[rand.Intn(len(suggestions.Orte))],
		Stimmung:      suggestions.Stimmungen[rand.Intn(len(suggestions.Stimmungen))],
		Stil:          suggestions.Stile[rand.Intn(len(suggestions.Stile))],
	})
}

func handleStats(c *gin.Context) {
	rateLimitLock.Lock()
	defer rateLimitLock.Unlock()

	c.JSON(http.StatusOK, StatsResponse{
		GlobalRequestsToday: globalRequestCount.count,
		GlobalLimit:         GlobalDailyLimit,
		EstimatedCostToday:  roundFloat(dailyCost.cost, 2),
		DailyBudget:         MaxDailyCost,
		BudgetRemaining:     roundFloat(MaxDailyCost-dailyCost.cost, 2),
		RateLimitPerIP:      RateLimitPerIP,
		ActiveIPs:           len(requestHistory),
	})
}

// validateStoryRequest checks required fields, field lengths and story
// length against the documented limits. Returns an empty string if the
// request is valid, otherwise a user-facing error message.
func validateStoryRequest(req prompt.StoryRequest) string {
	if strings.TrimSpace(req.Thema) == "" ||
		strings.TrimSpace(req.PersonenTiere) == "" ||
		strings.TrimSpace(req.Ort) == "" ||
		strings.TrimSpace(req.Stimmung) == "" {
		return "Thema, Personen/Tiere, Ort und Stimmung sind Pflichtfelder"
	}

	fields := map[string]string{
		"thema":          req.Thema,
		"personen_tiere": req.PersonenTiere,
		"ort":            req.Ort,
		"stimmung":       req.Stimmung,
		"stil":           req.Stil,
	}
	for name, value := range fields {
		if utf8.RuneCountInString(value) > MaxFieldLength {
			return fmt.Sprintf("Feld '%s' darf maximal %d Zeichen lang sein", name, MaxFieldLength)
		}
	}

	if req.Laenge < 1 {
		return "Länge muss mindestens 1 Minute sein"
	}
	if req.Laenge > MaxStoryLength {
		return fmt.Sprintf("Länge darf maximal %d Minuten sein", MaxStoryLength)
	}

	return ""
}

// logStory writes the log line for one story request. Never pass user input or
// IPs: the log must not keep what children typed or who they are.
func logStory(req prompt.StoryRequest, ergebnis string, attrs ...any) {
	// Klassenstufe is unvalidated client text; everything but "12" is treated as "34".
	klassenstufe := "34"
	if req.Klassenstufe == "12" {
		klassenstufe = "12"
	}
	level := slog.LevelInfo // an "abbruch" is the reader's choice, not a problem
	switch ergebnis {
	case "fehler":
		level = slog.LevelError
	case "abgelehnt":
		level = slog.LevelWarn
	}
	slog.Log(context.Background(), level, "story", append([]any{
		"ergebnis", ergebnis,
		"klassenstufe", klassenstufe,
		"laenge", req.Laenge,
		"modell", appConfig.DefaultModel,
	}, attrs...)...)
}

func handleGenerateStory(c *gin.Context) {
	var req prompt.StoryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"detail": err.Error()})
		return
	}

	// Validate
	if errMsg := validateStoryRequest(req); errMsg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"detail": errMsg})
		return
	}

	// Rate limiting
	ip := getClientIP(c)
	allowed, errMsg := acquireStorySlot(ip)
	if allowed {
		defer releaseStorySlot(ip)
		allowed, errMsg = checkRateLimit(ip)
	}
	if !allowed {
		logStory(req, "abgelehnt", "grund", errMsg)
		c.JSON(http.StatusTooManyRequests, gin.H{"detail": errMsg})
		return
	}

	// Ab hier wird die Antwort als NDJSON gestreamt. Der HTTP-Status 200 wird
	// jetzt sofort committed und geflusht - ein späterer Fehler kann also
	// keinen neuen HTTP-Statuscode mehr senden (Header sind bereits raus).
	// Fehler nach diesem Punkt werden stattdessen als In-Band "error"-Event
	// übertragen; der Client muss dieses Event unabhängig vom (bereits
	// erfolgreichen) HTTP-Status als Fehlschlag behandeln.
	c.Writer.Header().Set("Content-Type", "application/x-ndjson")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	c.Writer.WriteHeader(http.StatusOK)
	c.Writer.Flush()

	var writeLock sync.Mutex
	writeLine := func(b []byte) {
		writeLock.Lock()
		defer writeLock.Unlock()
		if _, err := c.Writer.Write(append(b, '\n')); err != nil {
			slog.Warn("Stream-Event nicht geschrieben", "grund", err.Error())
			return
		}
		c.Writer.Flush()
	}
	writeEvent := func(v interface{}) {
		b, err := json.Marshal(v)
		if err != nil {
			slog.Error("Stream-Event nicht serialisierbar", "grund", err.Error())
			return
		}
		writeLine(b)
	}

	// Blank lines keep proxies from cutting the idle connection while the
	// request waits in the model's queue; the client skips them.
	stopHeartbeat := make(chan struct{})
	var heartbeat sync.WaitGroup
	heartbeat.Go(func() {
		ticker := time.NewTicker(heartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stopHeartbeat:
				return
			case <-ticker.C:
				writeLine(nil)
			}
		}
	})
	// The writer must not be used after the handler has returned.
	defer heartbeat.Wait()
	defer close(stopHeartbeat)

	// Generate story using the story generator
	ctx, cancel := context.WithTimeout(c.Request.Context(), maxGenerationTime)
	defer cancel()
	start := time.Now()
	var timing []any // titel_ms is missing if no title ever arrived
	generatedStory, err := storyGenerator.Generate(ctx, req, story.StreamCallbacks{
		OnTitle: func(title string) {
			timing = append(timing, "titel_ms", time.Since(start).Milliseconds())
			writeEvent(streamTitleEvent{Type: "title", Title: title})
		},
		OnChunk: func(text string) {
			writeEvent(streamChunkEvent{Type: "chunk", Text: text})
		},
	})
	timing = append(timing, "dauer_ms", time.Since(start).Milliseconds())
	if err != nil {
		ergebnis := "fehler"
		if c.Request.Context().Err() != nil {
			ergebnis = "abbruch" // the reader closed the page
		}
		logStory(req, ergebnis, append(timing, "grund", err.Error())...)

		// A story that came back truncated or empty was still billed.
		if generatedStory != nil {
			settleCost(generatedStory.TokensUsed)
		}

		// checkRateLimit reserved a flat CostPerRequest estimate when the
		// request was admitted. Generation never produced a billable result,
		// so that reservation must be refunded - otherwise a misconfigured
		// provider or an upstream outage inflates dailyCost.cost on every
		// failed attempt until the daily budget trips and pauses the service
		// despite nothing having actually been spent.
		// Not on client disconnect or timeout though: tokens streamed until then are
		// billed, and refunding would let clients bypass the budget.
		if generatedStory == nil && ctx.Err() == nil {
			rateLimitLock.Lock()
			dailyCost.cost -= CostPerRequest
			// Nor is it the reader's fault: give the attempt back, or a short
			// model outage locks them out for an hour.
			if globalRequestCount.count > 0 {
				globalRequestCount.count--
			}
			if history := requestHistory[ip]; len(history) > 0 {
				requestHistory[ip] = history[:len(history)-1]
			}
			rateLimitLock.Unlock()
		}

		// Upstream errors can contain provider URLs/response bodies; keep
		// them in the server log only.
		writeEvent(streamErrorEvent{Type: "error", Detail: "Fehler beim Generieren der Geschichte. Bitte versuche es später erneut."})
		return
	}

	logStory(req, "ok", append(timing,
		"tokens", generatedStory.TokensUsed,
		"zeichen", utf8.RuneCountInString(generatedStory.Content))...)

	settleCost(generatedStory.TokensUsed)

	writeEvent(streamDoneEvent{
		Type:            "done",
		Grundwortschatz: generatedStory.Grundwortschatz,
		TokensUsed:      generatedStory.TokensUsed,
		Parameters: map[string]interface{}{
			"thema":          req.Thema,
			"personen_tiere": req.PersonenTiere,
			"ort":            req.Ort,
			"stimmung":       req.Stimmung,
			"stil":           req.Stil,
			"laenge":         req.Laenge,
			"klassenstufe":   req.Klassenstufe,
		},
	})
}

// settleCost replaces the flat CostPerRequest estimate that checkRateLimit
// reserved (to guard the budget against bursts of concurrent in-flight
// requests) with the real cost, instead of adding on top of it. Without a
// reported token count (provider ignores stream_options) the reservation
// stays, otherwise every story would count as free and the budget never trips.
func settleCost(tokensUsed int) {
	if tokensUsed <= 0 {
		return
	}
	actualCost := float64(tokensUsed) / 1000 * costPer1KTokens(appConfig.AIProvider)
	rateLimitLock.Lock()
	dailyCost.cost += actualCost - CostPerRequest
	rateLimitLock.Unlock()
}

// costPer1KTokens is a rough EUR estimate per 1000 tokens, overridable via
// COST_PER_1K_TOKENS for models priced differently.
func costPer1KTokens(provider string) float64 {
	if CostPer1KTokens >= 0 {
		return CostPer1KTokens
	}
	switch provider {
	case "ollama-cloud":
		return 0.0005
	case "ollama-local":
		return 0
	default:
		return 0.001
	}
}

// roundFloat rounds val to the given number of decimal places, half away from
// zero. BudgetRemaining goes negative once the real token cost overshoots the
// reserved estimate, so negative values have to round correctly too - the
// previous "+0.5 then truncate" trick rounded those towards zero instead.
func roundFloat(val float64, precision int) float64 {
	ratio := math.Pow(10, float64(precision))
	return math.Round(val*ratio) / ratio
}
