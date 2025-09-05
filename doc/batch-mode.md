# Batch Processing Mode Design

## Overview

Batch processing mode allows NOF to collect multiple Nostr messages and analyze them together in a single LLM query. This improves efficiency by reducing the number of LLM calls and enables contextual analysis across multiple messages.

## Command Structure

### New Command: `batch`

```bash
nof batch [flags]
```

### Arguments

| Flag | Type | Default | Description |
|------|------|---------|-------------|
| `--batch-size` | int | 20 | Number of messages to collect before processing |
| `--batch-timeout` | duration | 30s | Maximum time to wait for batch to fill |
| `--query` | string | required | Filter query for batch analysis |
| `--relay` | string | required | Nostr relay WebSocket URL |
| `--ollama-url` | string | http://localhost:11434 | Ollama API endpoint |
| `--ollama-model` | string | qwen3:0.6b | Model for analysis |
| `--mode` | string | simple | Filter mode (simple/relevance) |
| `--threshold` | int | 70 | Relevance threshold (0-100) |
| `--max-batches` | int | 0 | Maximum batches to process (0=unlimited) |
| `--verbose` | bool | false | Show all processed batches |
| `--debug` | bool | false | Enable debug output |

## Architecture

### Data Flow

1. **Message Collection Phase**
   - Connect to Nostr relay via WebSocket
   - Subscribe to text events (kind:1)
   - Collect messages into batch buffer
   - Trigger processing when:
     - Batch size reached OR
     - Batch timeout exceeded (with at least 1 message)

2. **Batch Processing Phase**
   - Combine batch messages into single structured prompt
   - Send to Ollama for analysis
   - Parse batch results
   - Display matching messages

3. **Result Display**
   - Show batch summary statistics
   - List matched messages with details
   - Include batch-level insights if available

### Batch Message Structure

```go
type MessageBatch struct {
    Messages      []NostrMessage
    CollectedAt   time.Time
    ProcessedAt   time.Time
    BatchNumber   int
    TotalMessages int
}

type BatchResult struct {
    BatchNumber   int
    Matches       []MatchResult
    Summary       string
    ProcessTime   time.Duration
}

type MatchResult struct {
    MessageIndex  int
    PubKey       string
    NPub         string
    Content      string
    Timestamp    time.Time
    Score        int      // For relevance mode
    Reasoning    string
}
```

## LLM Query Format

### Simple Mode Prompt Template

```
Analyze the following batch of {{.BatchSize}} Nostr messages for content matching: "{{.Query}}"

For each message, determine if it matches the query.

Messages:
{{range $index, $msg := .Messages}}
---
Message {{$index}}:
{{$msg.Content}}
---
{{end}}

Respond with JSON:
{
  "matches": [
    {
      "index": <message_index>,
      "matches": true/false,
      "reasoning": "<brief explanation>"
    }
  ],
  "summary": "<optional batch-level insights>"
}
```

### Relevance Mode Prompt Template

```
Score the relevance (0-100) of each Nostr message to: "{{.Query}}"

Messages:
{{range $index, $msg := .Messages}}
---
Message {{$index}}:
{{$msg.Content}}
---
{{end}}

Respond with JSON:
{
  "scores": [
    {
      "index": <message_index>,
      "score": <0-100>,
      "reasoning": "<brief explanation>"
    }
  ],
  "summary": "<optional batch-level insights>"
}
```

## Implementation Plan

### Phase 1: Command Setup
- Add `batch` command to Cobra CLI
- Define batch-specific flags
- Create batch configuration struct

### Phase 2: Message Collection
- Implement batch buffer with size/timeout triggers
- Handle concurrent message collection
- Add batch statistics tracking

### Phase 3: Batch Processing
- Create batch prompt templates
- Implement JSON response parsing
- Handle partial batch processing (timeout case)

### Phase 4: Result Display
- Format batch results output
- Show per-batch statistics
- Display matched messages with metadata

### Phase 5: Optimization
- Add batch result caching
- Implement retry logic for failed batches
- Add batch progress indicators

## Example Usage

```bash
# Basic batch processing with default size (20)
nof batch --query "bitcoin" --relay wss://relay.damus.io

# Custom batch size with timeout
nof batch --query "security" --relay wss://relay.damus.io --batch-size 50 --batch-timeout 1m

# Relevance mode with high threshold
nof batch --mode relevance --threshold 85 --query "programming golang" --relay wss://relay.damus.io

# Limited number of batches with verbose output
nof batch --query "nostr protocol" --relay wss://relay.damus.io --max-batches 5 --verbose
```

## Expected Output Format

```
=== Batch #1 (20 messages collected in 15.3s) ===
Processing batch with Ollama...
Matches found: 3/20

Match 1:
  NPub: npub1xyz...
  Time: 2025-01-05 14:30:22 UTC
  Score: 95 (relevance mode only)
  Content: "Just deployed a new Bitcoin Lightning node..."
  Reasoning: Direct mention of Bitcoin with technical context

Match 2:
  NPub: npub1abc...
  Time: 2025-01-05 14:31:45 UTC
  Score: 82 (relevance mode only)
  Content: "The crypto market is moving, BTC showing strength..."
  Reasoning: Contains Bitcoin abbreviation and market discussion

Batch Summary: High concentration of cryptocurrency discussions in this time window

---
Statistics:
  Total batches: 5
  Total messages: 100
  Total matches: 12
  Match rate: 12%
  Avg processing time: 2.1s per batch
```

## Benefits

1. **Efficiency**: Reduces LLM API calls by factor of batch_size
2. **Context**: LLM can identify patterns across messages
3. **Performance**: Better throughput for high-volume analysis
4. **Cost**: Lower API costs for paid LLM services
5. **Insights**: Batch-level summaries provide temporal patterns

## Considerations

- Memory usage increases with batch size
- Latency increases (wait for batch to fill)
- Error handling for partial batch failures
- JSON parsing robustness for LLM responses
- Rate limiting on Nostr relay connections