# Nostr-Ollama Filter - Go Implementation Guide

## 1. Project Structure

```
nostr-ollama-filter/
├── main.go              # Entry point and CLI setup
├── go.mod               # Go module definition
├── go.sum               # Dependency checksums
├── .env                 # Environment variables (optional)
├── .gitignore           # Git ignore file
├── plan.md              # Design specification
└── plan-go.md           # This implementation guide
```

## 2. Dependencies

### Required Packages
```go
github.com/gorilla/websocket    // WebSocket client for Nostr relay
github.com/joho/godotenv        // .env file loading
github.com/spf13/cobra          // CLI framework
```

### Standard Library Packages
```go
encoding/json    // JSON marshaling/unmarshaling
net/http         // HTTP client for Ollama API
net/url          // URL parsing
crypto/sha256    // For npub encoding
encoding/hex     // Hex encoding
time             // Timestamps and timeouts
fmt              // Formatting output
log              // Logging
os               // Environment variables
```

## 3. Data Structures

### 3.1 Configuration
```go
type Config struct {
    Query        string    // Natural language query
    MaxProcessed int       // Maximum messages to process
    MaxMatched   int       // Maximum matches to find
    RelayURL     string    // WebSocket relay URL
    OllamaURL    string    // Ollama API endpoint
    Model        string    // LLM model name
    Mode         string    // "simple" or "relevance"
    Threshold    int       // Relevance threshold (0-100)
    Debug        bool      // Enable debug logging
    Verbose      bool      // Output all results including non-matches
}
```

### 3.2 Nostr Protocol
```go
type NostrEvent struct {
    ID        string      `json:"id"`
    Kind      int         `json:"kind"`
    Content   string      `json:"content"`
    Tags      [][]string  `json:"tags"`
    PubKey    string      `json:"pubkey"`
    CreatedAt int64       `json:"created_at"`
    Sig       string      `json:"sig"`
}

type NostrMessage struct {
    Type           string      // "EVENT", "EOSE", "NOTICE"
    SubscriptionID string      // Subscription identifier
    Event          *NostrEvent // Event data (if Type == "EVENT")
}
```

### 3.3 Ollama API
```go
type OllamaRequest struct {
    Model  string `json:"model"`
    Prompt string `json:"prompt"`
    Format string `json:"format"`
    Stream bool   `json:"stream"`
}

type OllamaResponse struct {
    Response string `json:"response"`
}

// Simple mode response
type SimpleMatchResponse struct {
    Match  bool   `json:"match"`
    Reason string `json:"reason,omitempty"`
}

// Relevance mode response
type RelevanceResponse struct {
    RelevanceScore int    `json:"relevance_score"`
    Match          bool   `json:"match"`
    PrimaryTopic   string `json:"primary_topic"`
    Reason         string `json:"reason,omitempty"`
}
```

## 4. Implementation Guidelines

### 4.1 CLI Setup with Cobra
```go
var rootCmd = &cobra.Command{
    Use:   "nof",
    Short: "Filter Nostr messages using Ollama LLM",
    Run:   runFilter,
}

func init() {
    godotenv.Load() // Load .env file if present
    
    // Define flags with environment variable fallbacks
    rootCmd.Flags().String("query", getEnv("NOF_QUERY", ""), "Query for filtering")
    rootCmd.Flags().String("relay", getEnv("NOF_RELAY_URL", ""), "Relay URL")
    // ... other flags
    
    rootCmd.MarkFlagRequired("query")
    rootCmd.MarkFlagRequired("relay")
}
```

### 4.2 WebSocket Connection
```go
func connectToRelay(relayURL string) (*websocket.Conn, error) {
    dialer := websocket.DefaultDialer
    conn, _, err := dialer.Dial(relayURL, nil)
    return conn, err
}

func subscribeToEvents(conn *websocket.Conn) error {
    subscription := []interface{}{
        "REQ",
        "sub1",
        map[string]interface{}{
            "kinds": []int{1},
        },
    }
    return conn.WriteJSON(subscription)
}
```

### 4.3 Message Processing
```go
func readNostrMessage(conn *websocket.Conn) (*NostrMessage, error) {
    var raw []interface{}
    err := conn.ReadJSON(&raw)
    if err != nil {
        return nil, err
    }
    
    // Parse message type and extract event
    // ["EVENT", "sub_id", {event_object}]
    if len(raw) >= 3 && raw[0] == "EVENT" {
        // Marshal and unmarshal to convert to NostrEvent
        eventData, _ := json.Marshal(raw[2])
        var event NostrEvent
        json.Unmarshal(eventData, &event)
        
        return &NostrMessage{
            Type:           "EVENT",
            SubscriptionID: raw[1].(string),
            Event:          &event,
        }, nil
    }
    
    return &NostrMessage{Type: raw[0].(string)}, nil
}
```

### 4.4 Ollama Integration
```go
func checkWithOllama(config Config, content string) (interface{}, error) {
    client := &http.Client{Timeout: 30 * time.Second}
    
    // Build prompt based on mode
    var prompt string
    if config.Mode == "simple" {
        prompt = buildSimplePrompt(config.Query, content)
    } else {
        prompt = buildRelevancePrompt(config.Query, content)
    }
    
    req := OllamaRequest{
        Model:  config.Model,
        Prompt: prompt,
        Format: "json",
        Stream: false,
    }
    
    // Send request
    resp, err := client.Post(
        config.OllamaURL + "/api/generate",
        "application/json",
        bytes.NewBuffer(jsonData),
    )
    // Handle response and parse JSON
}
```

### 4.5 Output Formatting
```go
func printMatchedMessage(event *NostrEvent, response interface{}) {
    timestamp := time.Unix(event.CreatedAt, 0).Format("2006-01-02 15:04:05")
    npub := pubkeyToNpub(event.PubKey)
    
    fmt.Printf("\n--- Match Found ---\n")
    fmt.Printf("Time: %s\n", timestamp)
    fmt.Printf("Author: %s\n", npub)
    fmt.Printf("Event ID: %s\n", event.ID)
    
    // Handle different response types
    switch r := response.(type) {
    case SimpleMatchResponse:
        if r.Reason != "" {
            fmt.Printf("Reason: %s\n", r.Reason)
        }
    case RelevanceResponse:
        fmt.Printf("Relevance Score: %d\n", r.RelevanceScore)
        if r.Reason != "" {
            fmt.Printf("Reason: %s\n", r.Reason)
        }
    }
    
    fmt.Printf("Content:\n%s\n", event.Content)
    fmt.Printf("--- End ---\n\n")
}
```

## 5. Error Handling Patterns

### 5.1 Connection Errors
```go
conn, err := connectToRelay(config.RelayURL)
if err != nil {
    return fmt.Errorf("failed to connect to relay: %w", err)
}
defer conn.Close()
```

### 5.2 API Errors
```go
if resp.StatusCode != http.StatusOK {
    body, _ := io.ReadAll(resp.Body)
    return nil, fmt.Errorf("Ollama API error %d: %s", 
        resp.StatusCode, string(body))
}
```

### 5.3 JSON Parsing
```go
var response SimpleMatchResponse
if err := json.Unmarshal(data, &response); err != nil {
    log.Printf("Failed to parse response: %v", err)
    continue // Skip this message, don't fail entirely
}
```

## 6. Build and Deployment

### 6.1 Module Initialization
```bash
go mod init github.com/username/nostr-ollama-filter
go get github.com/gorilla/websocket
go get github.com/joho/godotenv
go get github.com/spf13/cobra
```

### 6.2 Build Commands
```bash
# Development build
go build -o nof main.go

# Production build with optimizations
go build -ldflags="-s -w" -o nof main.go

# Cross-compilation examples
GOOS=linux GOARCH=amd64 go build -o nof-linux-amd64
GOOS=darwin GOARCH=arm64 go build -o nof-darwin-arm64
GOOS=windows GOARCH=amd64 go build -o nof.exe
```

### 6.3 Testing Approach
```go
// main_test.go
func TestPubkeyToNpub(t *testing.T) {
    // Test npub encoding
}

func TestPromptBuilding(t *testing.T) {
    // Test prompt generation
}

func TestJSONParsing(t *testing.T) {
    // Test response parsing
}
```

## 7. Performance Optimizations

### 7.1 Connection Pooling
- Reuse HTTP client for multiple Ollama requests
- Maintain persistent WebSocket connection

### 7.2 Buffering
- Use buffered channels for message processing pipeline
- Implement rate limiting to avoid overwhelming Ollama

### 7.3 Concurrency Considerations
- Process messages sequentially to maintain order
- Consider goroutine pool for parallel LLM requests (with order preservation)

## 8. Debugging Support

### 8.1 Debug Logging Function
```go
func debugLog(config Config, format string, args ...interface{}) {
    if config.Debug {
        log.Printf("[DEBUG] "+format, args...)
    }
}
```

### 8.2 Debug Points
- WebSocket connection establishment
- Subscription confirmation
- Each message received
- LLM request/response
- JSON parsing results
- Match decisions