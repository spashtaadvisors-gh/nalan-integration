package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
"net/url"
	"os"
	"strings"
	"time"
)

type matchingOfferCaller interface {
	AcceptOffer(ctx context.Context, offerID, partnerID string) (int, []byte, error)
}

type matchingAvailabilityCaller interface {
Availability(ctx context.Context, partnerID string, available *bool) (int, []byte, error)
}

func (c *matchingOfferHTTPClient) Availability(ctx context.Context, partnerID string, available *bool) (int, []byte, error) {
	method := http.MethodGet
	var body []byte
	if available != nil {
		method = http.MethodPut
		body, _ = json.Marshal(map[string]bool{"isAvailable": *available})
	}
	endpoint := strings.TrimSuffix(strings.TrimRight(c.endpoint, "/"), "/offers") + "/partners/" + url.PathEscape(partnerID) + "/availability"
	request, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil { return 0, nil, err }
	request.Header.Set("Content-Type", "application/json")
	if c.serviceToken != "" { request.Header.Set("Authorization", "Bearer " + c.serviceToken) }
	response, err := c.client.Do(request)
	if err != nil { return 0, nil, err }
	defer response.Body.Close()
	result, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	if len(result) > 1<<20 { return 0, nil, errors.New("matching response too large") }
	return response.StatusCode, result, err
}

type matchingOfferHTTPClient struct {
	endpoint     string
	serviceToken string
	client       *http.Client
}

func newMatchingOfferHTTPClient(cfg settings) (*matchingOfferHTTPClient, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.internalMTLSEnabled {
		certificate, err := tls.LoadX509KeyPair(cfg.certFile, cfg.keyFile)
		if err != nil {
			return nil, fmt.Errorf("load gateway certificate for matching service: %w", err)
		}
		caPEM, err := os.ReadFile(cfg.matchingServiceCAFile)
		if err != nil {
			return nil, fmt.Errorf("read matching service CA file: %w", err)
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(caPEM) {
			return nil, errors.New("matching service CA file contains no valid certificates")
		}
		transport.TLSClientConfig = &tls.Config{
			MinVersion:   tls.VersionTLS12,
			Certificates: []tls.Certificate{certificate},
			RootCAs:      roots,
		}
	} else if !cfg.authOffLocalMode && strings.TrimSpace(cfg.matchingServiceToken) == "" {
		return nil, errors.New("MATCHING_SERVICE_TOKEN is required when internal mTLS is disabled")
	}
	return &matchingOfferHTTPClient{
		endpoint:     cfg.matchingServiceURL,
		serviceToken: cfg.matchingServiceToken,
		client: &http.Client{
			Timeout:   10 * time.Second,
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (c *matchingOfferHTTPClient) AcceptOffer(
	ctx context.Context,
	offerID, partnerID string,
) (int, []byte, error) {
	body, err := json.Marshal(struct {
		EventType     string `json:"eventType"`
		OfferID       string `json:"offerId"`
		PartnerUserID string `json:"partnerUserId"`
	}{
		EventType: "OfferAcceptedByPartner", OfferID: offerID, PartnerUserID: partnerID,
	})
	if err != nil {
		return 0, nil, fmt.Errorf("serialize offer acceptance: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, nil, fmt.Errorf("create matching service request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	if c.serviceToken != "" {
		request.Header.Set("Authorization", "Bearer "+c.serviceToken)
	}
	response, err := c.client.Do(request)
	if err != nil {
		return 0, nil, fmt.Errorf("call matching service: %w", err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	if err != nil {
		return 0, nil, fmt.Errorf("read matching service response: %w", err)
	}
	if len(responseBody) > 1<<20 {
		return 0, nil, errors.New("matching service response exceeds 1 MiB")
	}
	return response.StatusCode, responseBody, nil
}
