package story

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sashabaranov/go-openai"
	"github.com/sebastiansucker/mAIrchen/backend/pkg/analysis"
	"github.com/sebastiansucker/mAIrchen/backend/pkg/config"
	"github.com/sebastiansucker/mAIrchen/backend/pkg/data"
	"github.com/sebastiansucker/mAIrchen/backend/pkg/prompt"
)

// Story represents a generated story with metadata
type Story struct {
	Title           string   `json:"title"`
	Content         string   `json:"content"`
	Grundwortschatz []string `json:"grundwortschatz"`
	Model           string   `json:"model"`
	Provider        string   `json:"provider"`
	TokensUsed      int      `json:"tokens_used"`
	GenerationTime  float64  `json:"generation_time"`
}

// StreamCallbacks are invoked as the story is generated: OnTitle exactly
// once, then OnChunk zero or more times, before Generate returns.
type StreamCallbacks struct {
	OnTitle func(title string)
	OnChunk func(text string)
}

// Generator handles story generation
type Generator struct {
	config    *config.Config
	gwsDict   map[string]string // Klasse 3/4: whole list, 3/4 builds on 1/2
	gwsDict12 map[string]string // Klasse 1/2 section only
}

// NewGenerator creates a new story generator
func NewGenerator(cfg *config.Config) *Generator {
	return &Generator{
		config:    cfg,
		gwsDict:   analysis.ExtractGrundwortschatzWords(data.GrundwortschatzContent),
		gwsDict12: analysis.ExtractGrundwortschatzWords(prompt.Klasse12Grundwortschatz()),
	}
}

// titleBufferLimit is how many characters we accumulate while looking for a
// "TITEL:" marker before giving up and treating everything seen so far as
// the story body (the model didn't follow the requested format).
const titleBufferLimit = 200

// maxFallbackTitleLen is how long (in runes) an unmarked first line may be to
// still count as the title.
const maxFallbackTitleLen = 80

// Generate creates a story based on the given request, streaming the title
// and body text to the given callbacks as it arrives from the LLM.
// If the model answered but the story is truncated or empty, it returns an
// error together with a Story that only carries TokensUsed, because those
// tokens are billed anyway.
func (g *Generator) Generate(ctx context.Context, req prompt.StoryRequest, cb StreamCallbacks) (*Story, error) {
	startTime := time.Now()

	fmt.Printf("\n=== Story Generation Start ===\n")
	// No user input here: the log must not keep what children typed.
	fmt.Printf("Länge: %d min\n", req.Laenge)

	// Use configured model if not specified in request
	model := req.Model
	if model == "" {
		model = g.config.DefaultModel
	}
	fmt.Printf("Modell: %s\n", model)

	// Build prompts
	systemPrompt, userPrompt := prompt.BuildPrompt(req)

	// Create OpenAI client
	clientConfig := openai.DefaultConfig(g.config.OpenAIAPIKey)
	if g.config.OpenAIBaseURL != "" {
		clientConfig.BaseURL = g.config.OpenAIBaseURL
	}
	client := openai.NewClientWithConfig(clientConfig)

	// Thinking models (e.g. gemma4) otherwise reason invisibly for 15+ seconds
	// before the title. Ollama only: other providers may reject the field.
	reasoningEffort := ""
	if strings.HasPrefix(g.config.AIProvider, "ollama-") {
		reasoningEffort = openai.ReasoningEffortNone
	}

	stream, err := createChatCompletionStreamWithRetry(ctx, client, openai.ChatCompletionRequest{
		Model: model,
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: systemPrompt},
			{Role: openai.ChatMessageRoleUser, Content: userPrompt},
		},
		Temperature:         0.8,
		MaxCompletionTokens: 8000,
		StreamOptions:       &openai.StreamOptions{IncludeUsage: true},
		ReasoningEffort:     reasoningEffort,
	})
	if err != nil {
		return nil, fmt.Errorf("API request failed: %w", err)
	}
	defer func() {
		_ = stream.Close()
	}()

	parser := newStreamParser(cb)
	tokensUsed := 0
	truncated := false

	for {
		resp, recvErr := stream.Recv()
		if recvErr != nil {
			if errors.Is(recvErr, io.EOF) {
				break
			}
			return nil, fmt.Errorf("stream interrupted: %w", recvErr)
		}

		if resp.Usage != nil {
			tokensUsed = resp.Usage.TotalTokens
		}

		if len(resp.Choices) == 0 {
			continue
		}

		if resp.Choices[0].FinishReason == openai.FinishReasonLength {
			truncated = true
		}
		parser.feed(resp.Choices[0].Delta.Content)
	}
	if truncated {
		return &Story{TokensUsed: tokensUsed}, errors.New("story truncated: token limit reached")
	}
	parser.finish()

	title := parser.title
	storyText := parser.fullStory.String()
	body := strings.TrimSuffix(storyText, endeFooter)
	if strings.TrimSpace(body) == "" {
		return &Story{TokensUsed: tokensUsed}, errors.New("model returned an empty story")
	}

	fmt.Printf("API Response - Tokens: %d, Zeichen: %d\n", tokensUsed, len(storyText))

	// Find Grundwortschatz words, against the same list the prompt used, and
	// without the decorative footer ("Ende" is not a word the child read).
	gwsDict := g.gwsDict
	if req.Klassenstufe == "12" {
		gwsDict = g.gwsDict12
	}
	gwsWords := analysis.FindGrundwortschatzInText(body, gwsDict)

	generationTime := time.Since(startTime).Seconds()

	fmt.Printf("=== Generation abgeschlossen - Gesamt-Tokens: %d, Zeit: %.1fs ===\n\n", tokensUsed, generationTime)

	return &Story{
		Title:           title,
		Content:         storyText,
		Grundwortschatz: gwsWords,
		Model:           model,
		Provider:        g.config.AIProvider,
		TokensUsed:      tokensUsed,
		GenerationTime:  generationTime,
	}, nil
}

// streamRetryAttempts is how many extra tries are made to open the stream
// (i.e. up to this many retries after the first attempt) if the initial
// connection fails - e.g. a transient DNS lookup failure against a local
// Ollama host. Only the connection setup is retried, never anything after
// the first chunk has already reached the client, since re-sending from
// scratch at that point would show duplicated/inconsistent text.
const streamRetryAttempts = 2

var streamRetryDelay = 500 * time.Millisecond

func createChatCompletionStreamWithRetry(ctx context.Context, client *openai.Client, req openai.ChatCompletionRequest) (*openai.ChatCompletionStream, error) {
	var lastErr error
	for attempt := 0; attempt <= streamRetryAttempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(streamRetryDelay):
			}
			fmt.Printf("⚠️  Verbindungsaufbau fehlgeschlagen, Versuch %d/%d: %v\n", attempt+1, streamRetryAttempts+1, lastErr)
		}

		stream, err := client.CreateChatCompletionStream(ctx, req)
		if err == nil {
			return stream, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

// streamParser consumes incremental Delta.Content fragments from the LLM
// stream and turns them into title/chunk callbacks plus a fully accumulated,
// cleaned story text (needed for Grundwortschatz analysis).
type streamParser struct {
	cb StreamCallbacks

	titleResolved bool
	title         string
	titleBuf      strings.Builder

	lineBuf   strings.Builder
	fullStory strings.Builder
	endeFound bool
}

func newStreamParser(cb StreamCallbacks) *streamParser {
	return &streamParser{cb: cb}
}

func (p *streamParser) feed(fragment string) {
	if fragment == "" {
		return
	}

	if !p.titleResolved {
		p.titleBuf.WriteString(fragment)
		rest, resolved := p.tryResolveTitle()
		if !resolved {
			return
		}
		fragment = rest
	}

	p.feedBody(fragment)
}

// tryResolveTitle checks the accumulated title buffer for a complete
// "TITEL: ...\n" line. Returns the body text that followed the title line
// (if any) and whether the title has now been resolved (found, or given up
// on after titleBufferLimit characters).
func (p *streamParser) tryResolveTitle() (string, bool) {
	buf := p.titleBuf.String()

	if title, rest, found := findTitelMarker(buf); found {
		p.title = title
		p.titleResolved = true
		p.cb.OnTitle(p.title)
		return rest, true
	}

	if len(buf) >= titleBufferLimit {
		return p.resolveFallbackTitle(), true
	}

	return "", false
}

// resolveFallbackTitle picks a title from a buffer without a "TITEL:" marker
// and returns the remaining body. Models sometimes drop the marker but still
// start with the title: a short first line without closing punctuation.
func (p *streamParser) resolveFallbackTitle() string {
	buf := p.titleBuf.String()
	p.title = "Ohne Titel"
	p.titleResolved = true

	body := buf
	if first, rest, found := strings.Cut(strings.TrimLeft(buf, " \t\r\n"), "\n"); found && strings.TrimSpace(rest) != "" {
		line := strings.TrimSpace(strings.TrimLeft(removeMarkdownFormatting(first), "# "))
		if line != "" && utf8.RuneCountInString(line) <= maxFallbackTitleLen &&
			strings.TrimRight(line, ".!?:;,…\"“”«»") == line {
			p.title, body = line, rest
		}
	}

	p.cb.OnTitle(p.title)
	return body
}

func (p *streamParser) feedBody(fragment string) {
	for _, r := range fragment {
		if r == '\n' {
			p.flushLine(true)
			continue
		}
		p.lineBuf.WriteRune(r)
	}
}

// flushLine processes one completed (or, on finish(), final incomplete)
// line: strips markdown, checks for a standalone "ENDE" marker, and either
// emits it via OnChunk or (for ENDE) emits the decorative footer instead.
func (p *streamParser) flushLine(hadNewline bool) {
	if p.endeFound {
		p.lineBuf.Reset()
		return
	}

	line := removeMarkdownFormatting(p.lineBuf.String())
	p.lineBuf.Reset()

	if endeLineRegexp.MatchString(line) {
		p.endeFound = true
		// The footer goes into fullStory and OnChunk alike, so Content matches
		// what the reader saw; Generate trims it again before the
		// Grundwortschatz scan.
		p.fullStory.WriteString(endeFooter)
		p.cb.OnChunk(endeFooter)
		return
	}

	out := line
	if hadNewline {
		out += "\n"
	}
	if out == "" {
		return
	}
	p.fullStory.WriteString(out)
	p.cb.OnChunk(out)
}

// finish must be called once the stream has ended (io.EOF). It resolves the
// title if none was ever found, and flushes any trailing partial line.
func (p *streamParser) finish() {
	if !p.titleResolved {
		if strings.TrimSpace(p.titleBuf.String()) == "" {
			return // nothing received: no title, so the UI shows only the error
		}
		p.feedBody(p.resolveFallbackTitle())
	}

	if p.lineBuf.Len() > 0 {
		p.flushLine(false)
	}
}

// Centered by the frontend (.story-ende), which recognizes the leading star.
const endeFooter = "\n\n★ ENDE ★"

var endeLineRegexp = regexp.MustCompile(`(?i)^\s*ENDE\s*$`)

// findTitelMarker looks for a case-insensitive "TITEL:" marker followed by a
// newline in s. It returns the trimmed title text and everything after the
// title line, or found=false if no complete title line is present yet.
func findTitelMarker(s string) (title string, rest string, found bool) {
	upper := strings.ToUpper(s)
	idx := strings.Index(upper, "TITEL:")
	if idx < 0 {
		return "", "", false
	}

	afterMarker := s[idx+len("TITEL:"):]
	newlineIdx := strings.Index(afterMarker, "\n")
	if newlineIdx < 0 {
		return "", "", false
	}

	// Trim stars too: "**TITEL:** Der Hase" would otherwise yield "** Der Hase".
	title = strings.TrimFunc(afterMarker[:newlineIdx], func(r rune) bool { return r == '*' || unicode.IsSpace(r) })
	rest = strings.TrimLeft(afterMarker[newlineIdx+1:], " \t")
	return title, rest, true
}

var (
	boldRegexp         = regexp.MustCompile(`\*\*(.*?)\*\*`)
	italicRegexp       = regexp.MustCompile(`\*(.*?)\*`)
	trailingBoldRegexp = regexp.MustCompile(`\*\*\s*$`)
)

func removeMarkdownFormatting(text string) string {
	text = boldRegexp.ReplaceAllString(text, "$1")
	text = italicRegexp.ReplaceAllString(text, "$1")

	// Remove trailing markdown markers (e.g., "**Ende.**" -> "Ende.")
	text = strings.TrimRight(text, "*")
	return trailingBoldRegexp.ReplaceAllString(text, "")
}
