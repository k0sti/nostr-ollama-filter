# Nostr-Ollama Filter (NOF)

A defensive security tool for filtering Nostr protocol messages using local AI. NOF connects to Nostr relays via WebSocket and uses Ollama LLM for privacy-focused, local content analysis.

## Features

- **Local AI Processing**: All filtering happens locally using Ollama - no data sent to external services
- **Natural Language Queries**: Filter messages using plain English descriptions
- **Two Filter Modes**: 
  - Simple mode for binary match/no-match classification
  - Relevance mode with scored results (0-100)
- **Batch Processing**: Process multiple messages in a single LLM call for improved efficiency
- **Real-time Streaming**: Connect to any Nostr relay and filter messages as they arrive
- **Debug Support**: Comprehensive debugging options to understand filtering decisions

## Installation

### Prerequisites

1. **Go 1.24.5+** - Required for building from source
2. **Ollama** - Local LLM runtime
   ```bash
   # Install Ollama (Linux/Mac)
   curl -fsSL https://ollama.com/install.sh | sh
   
   # Pull a lightweight model (recommended)
   ollama pull qwen3:0.6b
   ```

### Build from Source

```bash
# Install dependencies
go mod download

# Build the binary
go build -o nof main.go
```

## Quick Start

### Basic Usage

Filter Nostr messages about Bitcoin:
```bash
./nof --query "bitcoin" --relay wss://relay.damus.io
```

### Relevance Mode

Score messages by relevance (0-100) with a threshold:
```bash
./nof --mode relevance --threshold 70 --query "programming discussions"
```

### Batch Processing

Process messages in batches for better performance:
```bash
./nof --batch --batch-size 20 --query "security vulnerabilities"
```

## Configuration

### Command Line Options

| Flag | Description | Default |
|------|-------------|---------|
| `--query` | Natural language filter query | "message is about bitcoin" |
| `--relay` | Nostr relay WebSocket URL | wss://relay.nostr.band |
| `--mode` | Filter mode: `simple` or `relevance` | simple |
| `--threshold` | Minimum score for relevance mode (0-100) | 60 |
| `--max-processed` | Maximum messages to process | 1000 |
| `--max-matched` | Maximum matches to display | 10 |
| `--batch` | Enable batch processing mode | false |
| `--batch-size` | Messages per batch | 20 |
| `--model` | Ollama model to use | qwen3:0.6b |
| `--ollama-url` | Ollama API endpoint | http://localhost:11434 |
| `--cutoff` | Max characters per message (0=unlimited) | 200 |
| `--debug` | Debug categories (see below) | "" |

### Environment Variables

All command-line options can be set via environment variables with the `NOF_` prefix:

```bash
export NOF_QUERY="technical discussions about cryptography"
export NOF_MODE=relevance
export NOF_THRESHOLD=80
export NOF_RELAY_URL=wss://relay.damus.io
./nof
```

### Configuration File

Create a `.env` file in the working directory:
```env
NOF_QUERY=bitcoin or cryptocurrency
NOF_MODE=relevance
NOF_THRESHOLD=75
NOF_OLLAMA_MODEL=llama3.2:3b
NOF_DEBUG=processing
```

Priority: CLI flags > Environment variables > .env file

## Debug Options

Enable detailed debugging with the `--debug` flag:

- `all` - Enable all debug output
- `prompt` - Show LLM prompts sent to Ollama
- `ollama` - Display Ollama API requests/responses
- `relay` - Show WebSocket relay operations
- `processing` - Display message processing statistics
- `nomatch` - Show non-matching messages with scores

Example:
```bash
./nof --debug prompt,ollama --query "nostr protocol"
```

## Examples

### Monitor Security Discussions
```bash
./nof --query "security vulnerability or exploit or CVE" \
      --mode relevance \
      --threshold 70 \
      --relay wss://relay.nostr.band
```

### Filter Technical Content
```bash
./nof --query "programming languages, code examples, or technical tutorials" \
      --mode relevance \
      --threshold 60 \
      --batch --batch-size 30
```

### Debug Message Processing
```bash
./nof --query "artificial intelligence" \
      --debug all \
      --max-processed 5 \
      --cutoff 500
```

### Using Different Models
```bash
# For better accuracy (requires more resources)
./nof --model llama3.2:3b --query "philosophical discussions"

# For faster processing
./nof --model qwen3:0.6b --query "bitcoin price"
```

## Output Format

Matched messages are displayed with structured headers:

```
#0042/#003 [85] 14:23:17 npub1qqs2wu4n0 event:a3f4d8e2
  REASON: Message discusses Bitcoin mining and energy consumption
  Bitcoin mining's environmental impact is often misunderstood...
```

Format: `#processed/#matched [score] timestamp npub event:id`
- `processed`: Total messages processed
- `matched`: Total matches found
- `score`: Relevance score (0-100, relevance mode only)
- `timestamp`: Message creation time
- `npub`: Author's public key (Nostr format)
- `event:id`: Unique event identifier

## Performance Tips

1. **Use Batch Mode**: For high-volume filtering, batch mode significantly reduces LLM calls
   ```bash
   ./nof --batch --batch-size 50 --query "your query"
   ```

2. **Choose Appropriate Models**: 
   - `qwen3:0.6b` - Fast, lightweight, good for simple queries
   - `llama3.2:3b` - More accurate, better for complex queries
   - `mixtral:8x7b` - Highest accuracy, requires significant resources

3. **Set Message Cutoff**: Limit message length to improve processing speed
   ```bash
   ./nof --cutoff 300 --query "your query"
   ```

4. **Optimize Thresholds**: In relevance mode, adjust threshold based on your needs
   - Lower (40-60): More matches, some false positives
   - Medium (60-80): Balanced precision/recall
   - High (80-100): Fewer matches, high precision

## Security & Privacy

- **100% Local Processing**: All AI inference happens on your machine via Ollama
- **No Data Collection**: NOF doesn't store or transmit message content
- **Defensive Tool**: Designed for content filtering and analysis only
- **Open Source**: Fully auditable codebase

## Troubleshooting

### Ollama Connection Issues
```bash
# Check if Ollama is running
curl http://localhost:11434/api/generate -d '{"model":"qwen3:0.6b","prompt":"test"}'

# Start Ollama if needed
ollama serve
```

### WebSocket Connection Failed
- Verify the relay URL is correct and accessible
- Some relays require authentication or have rate limits
- Try a different relay: `wss://relay.damus.io`, `wss://relay.nostr.band`

### Slow Processing
- Use batch mode: `--batch --batch-size 20`
- Switch to a smaller model: `--model qwen3:0.6b`
- Reduce message cutoff: `--cutoff 200`

## Contributing

Contributions are welcome! This is a defensive security tool for content filtering and analysis.

## License

[Specify your license here]

## Disclaimer

This tool is for defensive security purposes only. It's designed to help users filter and analyze public Nostr content for research, moderation, and content discovery. Users are responsible for complying with applicable laws and relay policies.