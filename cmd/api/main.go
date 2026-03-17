package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/charmbracelet/log"
)

type WebhookPayload struct {
	WABAId          string `json:"waba_id"`
	OwnerBusinessId string `json:"owner_business_id"`
	PartnerAppId    string `json:"partner_app_id"`
}

type PhoneNumbersResponse struct {
	Data []PhoneNumber `json:"data"`
}

type PhoneNumber struct {
	ID                 string `json:"id"`
	VerifiedName       string `json:"verified_name"`
	DisplayPhoneNumber string `json:"display_phone_number"`
	QualityRating      string `json:"quality_rating"`
}

type responseWriter struct {
	http.ResponseWriter
	statusCode int
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

func loggerMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		wrapped := &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}
		next(wrapped, r)
		log.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", wrapped.statusCode,
			"duration", time.Since(start),
			"ip", r.RemoteAddr,
		)
	}
}

func getPhoneNumbers(accessToken string, wabaId string) (*PhoneNumbersResponse, error) {
	url := fmt.Sprintf(
		"https://graph.facebook.com/v25.0/%s/phone_numbers?access_token=%s",
		wabaId,
		accessToken,
	)

	log.Info("fetching phone numbers", "waba_id", wabaId)

	resp, err := http.Get(url)
	if err != nil {
		return nil, fmt.Errorf("error fetching phone numbers: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("error reading response: %w", err)
	}

	log.Debug("graph api raw response", "body", string(body))

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %d: %s", resp.StatusCode, body)
	}

	var phoneNumbers PhoneNumbersResponse
	if err := json.Unmarshal(body, &phoneNumbers); err != nil {
		return nil, fmt.Errorf("error parsing response: %w", err)
	}

	return &phoneNumbers, nil
}

func main() {
	log.SetTimeFormat(time.RFC3339)
	log.SetReportCaller(true)

	var accessToken string

	flag.StringVar(&accessToken, "access_token", os.Getenv("ACCESS_TOKEN"), "ACCESS_TOKEN")

	flag.Parse()

	http.HandleFunc("POST /webhook", loggerMiddleware(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			log.Error("error reading body", "err", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		defer r.Body.Close()

		log.Debug("payload received", "body", string(body))

		var payload WebhookPayload
		if err := json.Unmarshal(body, &payload); err != nil {
			log.Error("error parsing payload", "err", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		if payload.WABAId == "" {
			log.Warn("missing waba_id")
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		log.Info("payload parsed",
			"waba_id", payload.WABAId,
			"owner_business_id", payload.OwnerBusinessId,
			"partner_app_id", payload.PartnerAppId,
		)

		phoneNumbers, err := getPhoneNumbers(accessToken, payload.WABAId)
		if err != nil {
			log.Error("error fetching phone numbers", "err", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		if len(phoneNumbers.Data) == 0 {
			log.Warn("no phone numbers found", "waba_id", payload.WABAId)
			w.WriteHeader(http.StatusOK)
			return
		}

		for _, phone := range phoneNumbers.Data {
			log.Info("phone number found",
				"id", phone.ID,
				"number", phone.DisplayPhoneNumber,
				"name", phone.VerifiedName,
				"quality", phone.QualityRating,
			)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(phoneNumbers)
	}))

	log.Info("mock backend started", "port", 8081)
	if err := http.ListenAndServe(":8081", nil); err != nil {
		log.Fatal("server error", "err", err)
	}
}
