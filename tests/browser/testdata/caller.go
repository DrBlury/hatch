// This separate Go application has no dependency on Hatch. Run only against
// the controlled loopback endpoint used in the onboarding walkthrough.
package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

func main() {
	req, err := http.NewRequest(http.MethodPost, os.Getenv("LOCAL_API")+"/v2/repairs", strings.NewReader(`{"machine":"lathe","hours":6,"urgent":true}`))
	if err != nil {
		log.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	token := os.Getenv("LOCAL_KEY")
	if token == "" {
		log.Fatal("Set LOCAL_KEY first.")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		log.Fatal(err)
	}
	if _, err = io.Copy(io.Discard, response.Body); err != nil {
		log.Fatal(err)
	}
	if err = response.Body.Close(); err != nil {
		log.Fatal(err)
	}
	if response.StatusCode != http.StatusAccepted {
		log.Fatal(response.Status)
	}
	fmt.Println(response.Header.Get("X-Request-ID"))
}
