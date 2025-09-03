#!/usr/bin/env bash

# Test script for nostr-ollama-filter

echo "Building the application..."
go build -o nof main.go

echo ""
echo "Testing simple mode (default)..."
echo "Command: ./nof --query 'bitcoin or cryptocurrency' --relay wss://relay.damus.io --max-processed 5 --debug"
./nof --query "bitcoin or cryptocurrency" --relay wss://relay.damus.io --max-processed 5 --debug

echo ""
echo "Testing relevance mode with threshold..."
echo "Command: ./nof --mode relevance --threshold 70 --query 'programming languages' --relay wss://relay.damus.io --max-processed 5 --debug"
./nof --mode relevance --threshold 70 --query "programming languages" --relay wss://relay.damus.io --max-processed 5 --debug

echo ""
echo "Test complete!"