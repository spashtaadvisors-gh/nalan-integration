package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	defaultGatewayURL = "wss://localhost:8445/ws"
	maxMessageSize    = 16 * 1024
)

type clientOptions struct {
	gatewayURL string
	token      string
	caFile     string
	insecure   bool
}

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "websocket simulator:", err)
		os.Exit(1)
	}
}

func run(args []string, input io.Reader, output, errorOutput io.Writer) error {
	options, err := parseOptions(args, os.Getenv, errorOutput)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	tlsConfig, err := clientTLSConfig(options.caFile, options.insecure)
	if err != nil {
		return err
	}
	fmt.Fprintln(output, "Enter one text message per line to send it. Ctrl-D disconnects.")
	return connectAndRun(context.Background(), options.gatewayURL, options.token, tlsConfig, input, output)
}

func parseOptions(args []string, getenv func(string) string, errorOutput io.Writer) (clientOptions, error) {
	options := clientOptions{
		gatewayURL: defaultGatewayURL,
	}
	flags := flag.NewFlagSet("ws-simulator", flag.ContinueOnError)
	flags.SetOutput(errorOutput)
	flags.StringVar(&options.gatewayURL, "url", envOrDefault("WS_GATEWAY_URL", defaultGatewayURL),
		"WebSocket URL (default: WS_GATEWAY_URL or "+defaultGatewayURL+")")
	flags.StringVar(&options.token, "token", "", "Mobile Auth access token")
	flags.StringVar(&options.caFile, "ca", strings.TrimSpace(getenv("WEBSOCKET_GATEWAY_CA_FILE")),
		"CA certificate PEM file for the gateway TLS certificate")
	flags.BoolVar(&options.insecure, "insecure", false,
		"skip TLS certificate verification (development only)")
	if err := flags.Parse(args); err != nil {
		return clientOptions{}, err
	}
	if flags.NArg() != 0 {
		return clientOptions{}, fmt.Errorf("unexpected positional arguments: %s", strings.Join(flags.Args(), " "))
	}
	options.token = strings.TrimSpace(options.token)
	if options.token == "" {
		return clientOptions{}, errors.New("-token must contain a valid Mobile Auth access token")
	}
	parsedURL, err := url.Parse(options.gatewayURL)
	if err != nil || (parsedURL.Scheme != "wss" && parsedURL.Scheme != "ws") || parsedURL.Host == "" {
		return clientOptions{}, fmt.Errorf("invalid WebSocket URL %q: expected ws:// or wss:// URL", options.gatewayURL)
	}
	return options, nil
}

func envOrDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func clientTLSConfig(caFile string, insecure bool) (*tls.Config, error) {
	config := &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: insecure,
	}
	if caFile == "" {
		return config, nil
	}
	caPEM, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("read gateway CA certificate %q: %w", caFile, err)
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, fmt.Errorf("load system CA certificates: %w", err)
	}
	if roots == nil {
		roots = x509.NewCertPool()
	}
	if !roots.AppendCertsFromPEM(caPEM) {
		return nil, fmt.Errorf("gateway CA certificate %q contains no valid PEM certificates", caFile)
	}
	config.RootCAs = roots
	return config, nil
}

func connectAndRun(
	ctx context.Context,
	gatewayURL, token string,
	tlsConfig *tls.Config,
	input io.Reader,
	output io.Writer,
) error {
	dialer := *websocket.DefaultDialer
	dialer.HandshakeTimeout = 10 * time.Second
	if tlsConfig != nil {
		dialer.TLSClientConfig = tlsConfig
	}
	headers := make(map[string][]string)
	headers["Authorization"] = []string{"Bearer " + token}
	socket, response, err := dialer.DialContext(ctx, gatewayURL, headers)
	if err != nil {
		if response != nil {
			if response.Body != nil {
				response.Body.Close()
			}
			return fmt.Errorf("connect to gateway (HTTP %s): %w", response.Status, err)
		}
		return fmt.Errorf("connect to gateway: %w", err)
	}
	defer socket.Close()

	printer := synchronizedPrinter{writer: output}
	printer.printf("Connected to %s\n", gatewayURL)
	readDone := make(chan error, 1)
	go func() {
		for {
			messageType, message, err := socket.ReadMessage()
			if err != nil {
				if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
					readDone <- nil
				} else {
					readDone <- fmt.Errorf("read from gateway: %w", err)
				}
				return
			}
			switch messageType {
			case websocket.TextMessage:
				printer.printf("RECEIVED: %s\n", message)
			case websocket.BinaryMessage:
				printer.printf("RECEIVED (binary hex): %s\n", hex.EncodeToString(message))
			default:
				printer.printf("RECEIVED (message type %d): %s\n", messageType, message)
			}
		}
	}()

	type inputLine struct {
		value string
		err   error
		eof   bool
	}
	lines := make(chan inputLine)
	stopInput := make(chan struct{})
	defer close(stopInput)
	sendInput := func(line inputLine) bool {
		select {
		case lines <- line:
			return true
		case <-stopInput:
			return false
		}
	}
	go func() {
		scanner := bufio.NewScanner(input)
		scanner.Buffer(make([]byte, 1024), 64*1024)
		for scanner.Scan() {
			if !sendInput(inputLine{value: scanner.Text()}) {
				return
			}
		}
		sendInput(inputLine{err: scanner.Err(), eof: true})
		close(lines)
	}()

	for {
		select {
		case err := <-readDone:
			return err
		case line, ok := <-lines:
			if !ok || line.eof {
				if line.err != nil {
					return fmt.Errorf("read console input: %w", line.err)
				}
				_ = socket.WriteControl(websocket.CloseMessage,
					websocket.FormatCloseMessage(websocket.CloseNormalClosure, "console input closed"),
					time.Now().Add(time.Second))
				select {
				case err := <-readDone:
					return err
				case <-time.After(2 * time.Second):
					return nil
				}
			}
			if line.value == "" {
				continue
			}
			if len(line.value) > maxMessageSize {
				return fmt.Errorf("message exceeds gateway limit of %d bytes", maxMessageSize)
			}
			if err := socket.WriteMessage(websocket.TextMessage, []byte(line.value)); err != nil {
				return fmt.Errorf("send message to gateway: %w", err)
			}
			printer.printf("SENT: %s\n", line.value)
		}
	}
}

type synchronizedPrinter struct {
	mu     sync.Mutex
	writer io.Writer
}

func (printer *synchronizedPrinter) printf(format string, values ...any) {
	printer.mu.Lock()
	defer printer.mu.Unlock()
	_, _ = fmt.Fprintf(printer.writer, format, values...)
}
