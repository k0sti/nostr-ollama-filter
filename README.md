# Nostr-Ollama Filter (NOF)

A command-line utility that filters Nostr protocol messages using AI-powered natural language understanding via local Ollama LLM.

## Features

- **Two filtering modes**: Simple (binary match) and Relevance (scored 0-100)
- **Privacy-focused**: All LLM processing happens locally via Ollama
- **Flexible configuration**: CLI flags, environment variables, and `.env` file support
- **Real-time filtering**: Connects to Nostr relays via WebSocket
- **Human-readable output**: Converts public keys to npub format, includes timestamps

## Installation

### Prerequisites

1. **Go 1.21+** (for building from source)
2. **Ollama** running locally with a compatible model (e.g., phi4-mini)

### Build from Source

```bash
git clone https://github.com/yourusername/nostr-ollama-filter.git
cd nostr-ollama-filter
go build -o nof main.go
```

## Usage

### Basic Usage

```bash
# Simple mode (default) - binary matching
./nof --query "bitcoin or cryptocurrency" --relay wss://relay.damus.io

# Relevance mode - scored matching with threshold
./nof --mode relevance --threshold 70 --query "programming languages" --relay wss://relay.damus.io
```

### Configuration Options

| Flag | Environment Variable | Default | Description |
|------|---------------------|---------|-------------|
| `--query` | `NOF_QUERY` | (required) | Natural language query for filtering |
| `--relay` | `NOF_RELAY_URL` | (required) | WebSocket URL of Nostr relay |
| `--ollama` | `NOF_OLLAMA_URL` | http://localhost:11434 | Ollama API endpoint |
| `--model` | `NOF_OLLAMA_MODEL` | phi4-mini | LLM model to use |
| `--max-processed` | `NOF_MAX_PROCESSED` | 1000 | Maximum messages to process |
| `--max-matched` | `NOF_MAX_MATCHED` | 10 | Stop after finding N matches |
| `--mode` | `NOF_MODE` | simple | Filtering mode (simple/relevance) |
| `--threshold` | `NOF_THRESHOLD` | 60 | Min relevance score to display |
| `--verbose` | `NOF_VERBOSE` | false | Output all results including non-matches |
| `--debug` | `NOF_DEBUG` | false | Enable debug logging |

### Environment Configuration

Create a `.env` file in the working directory:

```bash
cp env.example .env
# Edit .env with your settings
```

Priority order: CLI flags > Environment variables > .env file

## Filtering Modes

### Simple Mode
- Binary classification: match or no match
- Responds with boolean result and optional reason
- Best for yes/no filtering decisions

### Relevance Mode
- Scores messages from 0-100 based on relevance
- Only displays messages with score ≥ threshold
- Includes topic analysis and detailed reasoning
- Best for nuanced content discovery

## Output Format

### Matched Messages
Full display with:
- Timestamp
- Author (npub format)
- Event ID
- Reason/explanation
- Relevance score (relevance mode only)
- Full message content

### Verbose Mode
When `--verbose` is enabled, non-matching messages are shown in compact format:
- Simple mode: `[HH:MM:SS] <reason> truncated_content...`
- Relevance mode: `[HH:MM:SS] (score: XX) <topic> truncated_content...`

## Examples

### Find technical discussions
```bash
./nof --query "rust programming or systems development" \
      --relay wss://relay.damus.io \
      --max-processed 100
```

### High-relevance financial news
```bash
./nof --mode relevance \
      --threshold 80 \
      --query "market analysis or trading strategies" \
      --relay wss://relay.nostr.band
```

### Debug mode for troubleshooting
```bash
./nof --query "nostr protocol" \
      --relay wss://relay.damus.io \
      --debug \
      --max-processed 10
```

### Verbose output to see all processed messages
```bash
./nof --query "artificial intelligence" \
      --relay wss://relay.damus.io \
      --verbose \
      --max-processed 50
```

## Troubleshooting

### Ollama not responding
- Ensure Ollama is running: `ollama serve`
- Check model is available: `ollama list`
- Verify endpoint: `curl http://localhost:11434/api/tags`

### No matches found
- Try broader queries
- Lower the threshold in relevance mode
- Increase --max-processed limit
- Enable debug mode to see what's being evaluated

## License

MIT