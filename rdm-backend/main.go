// main.go
package main

import (
	"flag"
	"log"
	"net/http"
	"strconv"
)

var baseUrl = "http://localhost:8080"
var overrideID = ""
var overrideName = ""

func main() {

	portConfig := flag.Int("port", 8080, "port to listen on")
	localConfig := flag.Bool("local", false, "run in local mode")

	port := ":" + strconv.Itoa(*portConfig)

	flag.Parse()

	auth, err := NewAuthStruct(*localConfig, overrideID, overrideName)
	if err != nil {
		log.Fatalf("failed to create auth struct: %v", err)
	}

	if auth.local {
		http.Handle("/", http.FileServer(http.Dir("../rdm-frontend/dist")))
	} else {
		http.Handle("/", http.FileServer(http.Dir("./resources/web")))
	}
	http.HandleFunc("/api/auth/session", auth.getSession)

	http.HandleFunc("/api/auth/discord/login", auth.loginDiscord)
	http.HandleFunc("/api/auth/discord/callback", auth.discordCallback)

	http.HandleFunc("/api/auth/logout", auth.logout)

	http.HandleFunc("/api/auth/admin", auth.isAdmin)

	http.HandleFunc("/api/awards/categories", auth.handleGetCategories)

	http.HandleFunc("GET /api/awards/categories/{categoryID}/suggestions", auth.handleCategorySuggestions)
	http.HandleFunc("PUT /api/awards/categories/{categoryID}/suggestions", auth.handleSuggestionUpsert)

	http.HandleFunc("/api/awards/suggestions/mine", auth.handleMineSuggestions)

	//Nominations, cases, and voting
	http.HandleFunc("GET /api/awards/nomination-status", auth.handleNominationStatus)
	http.HandleFunc("GET /api/awards/categories/{categoryId}/nomination-status", auth.handleCategoryNominationStatus)
	http.HandleFunc("GET /api/awards/cases/assignments/mine", auth.handleMineCases)
	http.HandleFunc("PUT /api/awards/nominees/{nomineeId}/cases/mine", auth.addMineCases)
	http.HandleFunc("GET /api/awards/ballot", auth.handleBallot)
	http.HandleFunc("PUT /api/awards/categories/{categoryId}/votes", auth.handleCategoryVotes)

	http.HandleFunc("GET /api/admin/awards/nominees", auth.handleAdminNominees)
	http.HandleFunc("POST /api/admin/awards/nominees", auth.handleAdminNomineeUpsert)
	http.HandleFunc("DELETE /api/admin/awards/nominees", auth.handleAdminNomineeDelete)
	http.HandleFunc("PATCH /api/admin/awards/categories/{categoryId}/nomination-state", auth.handleAdminCategoryNominationState)
	http.HandleFunc("POST /api/admin/awards/categories/{categoryId}/reset", auth.handleAdminCategoryReset)
	http.HandleFunc("GET /api/admin/awards/categories/{categoryId}/voting", auth.handleAdminCategoryVoting)
	http.HandleFunc("POST /api/admin/awards/categories/{categoryId}/voting/phases", auth.handleAdminStartVotingPhase)
	http.HandleFunc("PATCH /api/admin/awards/categories/{categoryId}/voting/phases/current", auth.handleAdminEndVotingPhase)

	http.HandleFunc("/api/admin/viewSuggestions", auth.handleViewSuggestions)
	http.HandleFunc("/api/admin/upsert/Categories", auth.handleCategoryUpsert)
	http.HandleFunc("/api/admin/delete/Categories", auth.handleCategoryDeletion)

	log.Println("Listening on http://localhost" + port)
	log.Fatal(http.ListenAndServe(port, corsMiddleware(http.DefaultServeMux, *localConfig)))
}
