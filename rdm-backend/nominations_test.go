package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
)

func newTestDB(t *testing.T) *DB {
	t.Helper()
	conn, err := sqlx.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	db := &DB{db: conn}
	if err := db.createSchema(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})
	return db
}

func addTestCategory(t *testing.T, db *DB, name string) int64 {
	t.Helper()
	result, err := db.db.Exec(`INSERT INTO categories (name, "order") VALUES (?, 1)`, name)
	if err != nil {
		t.Fatal(err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func addTestUser(t *testing.T, db *DB, discordID string) *User {
	t.Helper()
	user, err := db.getOrCreateUser(discordID)
	if err != nil {
		t.Fatal(err)
	}
	return user
}

func addTestSuggestion(t *testing.T, db *DB, categoryID, userID int64) {
	t.Helper()
	if _, err := db.db.Exec(`INSERT INTO suggestions (category_id, text, updated_at, nominator_id) VALUES (?, ?, ?, ?)`, categoryID, "suggestion", time.Now(), userID); err != nil {
		t.Fatal(err)
	}
}

func addTestNominee(t *testing.T, db *DB, categoryID int64, discordID, title string) int64 {
	t.Helper()
	input := NomineeInput{
		CategoryID:      int64ID(categoryID),
		Title:           title,
		Description:     "Description",
		ImageURLs:       []string{},
		AssignedUserIDs: []string{discordID},
	}
	if err := db.upsertNominee(nil, input); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := db.db.Get(&id, `SELECT id FROM nominees WHERE title = ?`, title); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestVotingIsIsolatedByCategoryAndPhase(t *testing.T) {
	db := newTestDB(t)
	categoryA := addTestCategory(t, db, "A")
	categoryB := addTestCategory(t, db, "B")
	user := addTestUser(t, db, "voter")
	addTestSuggestion(t, db, categoryA, user.ID)
	addTestSuggestion(t, db, categoryB, user.ID)
	nomineeA1 := addTestNominee(t, db, categoryA, user.DiscordID, "A1")
	nomineeA2 := addTestNominee(t, db, categoryA, user.DiscordID, "A2")
	nomineeB := addTestNominee(t, db, categoryB, user.DiscordID, "B1")

	if err := db.startVotingPhase(categoryA, 1, []int64{}); err != nil {
		t.Fatal(err)
	}
	if err := db.startVotingPhase(categoryB, 1, []int64{}); err != nil {
		t.Fatal(err)
	}
	if err := db.replaceMyVotes(user.ID, categoryA, []int64{nomineeA1}); err != nil {
		t.Fatal(err)
	}
	if err := db.replaceMyVotes(user.ID, categoryA, []int64{nomineeA2}); err != nil {
		t.Fatal(err)
	}
	if err := db.replaceMyVotes(user.ID, categoryB, []int64{nomineeB}); err != nil {
		t.Fatal(err)
	}

	stateA, err := db.categoryVotingState(categoryA)
	if err != nil {
		t.Fatal(err)
	}
	if stateA.VotesCast != 1 || stateA.NomineeVoteCounts["1"] != 0 || stateA.NomineeVoteCounts["2"] != 1 {
		t.Fatalf("unexpected category A tally: %+v", stateA)
	}
	stateB, err := db.categoryVotingState(categoryB)
	if err != nil {
		t.Fatal(err)
	}
	if stateB.VotesCast != 1 || stateB.NomineeVoteCounts[strconv.FormatInt(nomineeB, 10)] != 1 {
		t.Fatalf("unexpected category B tally: %+v", stateB)
	}
	if err := db.startVotingPhase(categoryA, 1, []int64{}); !errors.Is(err, ErrVotingPhaseConflict) {
		t.Fatalf("starting over an open phase: got %v, want conflict", err)
	}
	if err := db.endVotingPhase(categoryA); err != nil {
		t.Fatal(err)
	}
	if err := db.startVotingPhase(categoryA, 1, []int64{nomineeA2}); err != nil {
		t.Fatal(err)
	}
	if err := db.replaceMyVotes(user.ID, categoryA, []int64{nomineeA1}); err != nil {
		t.Fatal(err)
	}
	if err := db.replaceMyVotes(user.ID, categoryA, []int64{nomineeA1, nomineeA1}); !errors.Is(err, ErrInvalidNomination) {
		t.Fatalf("duplicate votes: got %v, want validation error", err)
	}

	ballot, err := db.getBallot(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ballot[0].Voting.MyVoteIDs, []int64{nomineeA1}) || !reflect.DeepEqual(ballot[1].Voting.MyVoteIDs, []int64{nomineeB}) {
		t.Fatalf("current votes crossed categories or phases: %+v", ballot)
	}
	var oldPhaseVotes int
	if err := db.db.Get(&oldPhaseVotes, `SELECT COUNT(*) FROM voting_selections WHERE phase_id = (SELECT id FROM voting_phases WHERE category_id = ? AND phase = 1) AND nominee_id = ?`, categoryA, nomineeA2); err != nil {
		t.Fatal(err)
	}
	if oldPhaseVotes != 1 {
		t.Fatalf("phase 1 vote was not preserved: count=%d", oldPhaseVotes)
	}
}

func TestResetCategoryStateClearsVotingAndPreservesNominees(t *testing.T) {
	db := newTestDB(t)
	categoryA := addTestCategory(t, db, "A")
	categoryB := addTestCategory(t, db, "B")
	user := addTestUser(t, db, "writer-and-voter")
	addTestSuggestion(t, db, categoryA, user.ID)
	addTestSuggestion(t, db, categoryB, user.ID)
	nomineeA := addTestNominee(t, db, categoryA, user.DiscordID, "A nominee")
	nomineeB := addTestNominee(t, db, categoryB, user.DiscordID, "B nominee")
	if err := db.saveMyCase(user.ID, nomineeA, NominationCaseInput{Text: "Keep this case", ImageURLs: []string{}}); err != nil {
		t.Fatal(err)
	}
	for _, entry := range []struct{ categoryID, nomineeID int64 }{
		{categoryA, nomineeA},
		{categoryB, nomineeB},
	} {
		if err := db.startVotingPhase(entry.categoryID, 1, []int64{}); err != nil {
			t.Fatal(err)
		}
		if err := db.replaceMyVotes(user.ID, entry.categoryID, []int64{entry.nomineeID}); err != nil {
			t.Fatal(err)
		}
	}

	if err := db.resetCategoryState(categoryA); err != nil {
		t.Fatal(err)
	}
	var phaseCount int
	if err := db.db.Get(&phaseCount, `SELECT COUNT(*) FROM voting_phases WHERE category_id = ?`, categoryA); err != nil {
		t.Fatal(err)
	}
	if phaseCount != 0 {
		t.Fatalf("reset category retained %d voting phases", phaseCount)
	}
	for table, count := range map[string]int{
		"voting_phases":     1,
		"voting_ballots":    1,
		"voting_selections": 1,
	} {
		if err := db.db.Get(&phaseCount, `SELECT COUNT(*) FROM `+table); err != nil {
			t.Fatal(err)
		}
		if phaseCount != count {
			t.Fatalf("%s count = %d, want %d (other category history should remain)", table, phaseCount, count)
		}
	}
	statusA, err := db.getCategoryNominationStatus(categoryA)
	if err != nil {
		t.Fatal(err)
	}
	statusB, err := db.getCategoryNominationStatus(categoryB)
	if err != nil {
		t.Fatal(err)
	}
	if !statusA.IsNominationOpen || statusB.IsNominationOpen {
		t.Fatalf("category collection state after partial reset: A=%+v B=%+v", statusA, statusB)
	}
	seasonStatus, err := db.getNominationStatus()
	if err != nil {
		t.Fatal(err)
	}
	if !seasonStatus.IsVotingOpen {
		t.Fatal("resetting one category unlocked case submissions while another category still has voting history")
	}
	stateB, err := db.categoryVotingState(categoryB)
	if err != nil {
		t.Fatal(err)
	}
	if stateB.Phase != 1 || stateB.VotesCast != 1 || stateB.NomineeVoteCounts[strconv.FormatInt(nomineeB, 10)] != 1 {
		t.Fatalf("other category voting state changed: %+v", stateB)
	}

	for query, args := range map[string][]any{
		`SELECT COUNT(*) FROM nominees WHERE id = ?`:                    {nomineeA},
		`SELECT COUNT(*) FROM nominee_assignments WHERE nominee_id = ?`: {nomineeA},
		`SELECT COUNT(*) FROM nomination_cases WHERE nominee_id = ?`:    {nomineeA},
		`SELECT COUNT(*) FROM suggestions WHERE category_id = ?`:        {categoryA},
	} {
		var count int
		if err := db.db.Get(&count, query, args...); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("preserved category data count for %q = %d, want 1", query, count)
		}
	}

	if err := db.resetCategoryState(categoryB); err != nil {
		t.Fatal(err)
	}
	seasonStatus, err = db.getNominationStatus()
	if err != nil {
		t.Fatal(err)
	}
	if seasonStatus.IsVotingOpen {
		t.Fatal("resetting the last voting category did not unlock case submissions")
	}
	stateA, err := db.categoryVotingState(categoryA)
	if err != nil {
		t.Fatal(err)
	}
	if stateA.Phase != 0 || stateA.IsOpen || stateA.VotesCast != 0 || stateA.NomineeVoteCounts[strconv.FormatInt(nomineeA, 10)] != 0 {
		t.Fatalf("unexpected category voting state after reset: %+v", stateA)
	}
}

func TestCasesAreAssignmentScopedAnonymousAndLockedAtVotingStart(t *testing.T) {
	db := newTestDB(t)
	categoryID := addTestCategory(t, db, "Cases")
	writer := addTestUser(t, db, "writer")
	otherUser := addTestUser(t, db, "other")
	addTestSuggestion(t, db, categoryID, writer.ID)
	nomineeID := addTestNominee(t, db, categoryID, writer.DiscordID, "Nominee")

	assignments, err := db.listMyAssignments(writer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(assignments) != 1 || assignments[0].MyCase != nil {
		t.Fatalf("unexpected initial assignments: %+v", assignments)
	}
	otherAssignments, err := db.listMyAssignments(otherUser.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(otherAssignments) != 0 {
		t.Fatalf("unassigned user received assignments: %+v", otherAssignments)
	}
	caseInput := NominationCaseInput{Text: "A plain text case", ImageURLs: []string{}}
	if err := db.saveMyCase(otherUser.ID, nomineeID, caseInput); !errors.Is(err, ErrNotAssigned) {
		t.Fatalf("unassigned case write: got %v, want assignment error", err)
	}
	if err := db.saveMyCase(writer.ID, nomineeID, caseInput); err != nil {
		t.Fatal(err)
	}
	assignments, err = db.listMyAssignments(writer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if assignments[0].MyCase == nil || assignments[0].MyCase.Text != caseInput.Text {
		t.Fatalf("writer's case was not returned: %+v", assignments[0])
	}

	ballot, err := db.getBallot(otherUser.ID)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(ballot)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "author") || strings.Contains(string(encoded), "assignedUserIds") || strings.Contains(string(encoded), writer.DiscordID) {
		t.Fatalf("ballot contains case author metadata: %s", encoded)
	}
	if strings.Contains(string(encoded), `"criteria"`) || strings.Contains(string(encoded), `"locked"`) || strings.Contains(string(encoded), `"maxSuggestions"`) {
		t.Fatalf("ballot exposes admin-only category settings: %s", encoded)
	}
	if err := db.startVotingPhase(categoryID, 1, []int64{}); err != nil {
		t.Fatal(err)
	}
	collectionStatus, err := db.getCategoryNominationStatus(categoryID)
	if err != nil {
		t.Fatal(err)
	}
	if collectionStatus.IsNominationOpen {
		t.Fatal("starting a voting phase did not close category nomination collection")
	}
	if _, err := db.setCategoryNominationOpen(categoryID, true); !errors.Is(err, ErrNominationClosed) {
		t.Fatalf("reopening collection after voting began: got %v, want closed error", err)
	}
	status, err := db.getNominationStatus()
	if err != nil {
		t.Fatal(err)
	}
	if !status.IsVotingOpen {
		t.Fatalf("case lock not exposed in season status: %+v", status)
	}
	if err := db.saveMyCase(writer.ID, nomineeID, caseInput); !errors.Is(err, ErrCasesClosed) {
		t.Fatalf("case write after voting starts: got %v, want closed error", err)
	}
	if err := db.endVotingPhase(categoryID); err != nil {
		t.Fatal(err)
	}
	status, err = db.getNominationStatus()
	if err != nil {
		t.Fatal(err)
	}
	if !status.IsVotingOpen {
		t.Fatalf("case lock was lost between phases: %+v", status)
	}
}

func TestNominationCollectionStateIsCategoryScoped(t *testing.T) {
	db := newTestDB(t)
	closedCategoryID := addTestCategory(t, db, "Closed")
	openCategoryID := addTestCategory(t, db, "Open")
	user := addTestUser(t, db, "submitter")
	if err := db.upsertSuggestions([]NominationSuggestion{{Text: "existing entry"}}, closedCategoryID, user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(`INSERT INTO category_nomination_settings (category_id, is_open) VALUES (?, 0)`, closedCategoryID); err != nil {
		t.Fatal(err)
	}
	err := db.upsertSuggestions([]NominationSuggestion{{Text: "late entry"}}, closedCategoryID, user.ID)
	if !errors.Is(err, ErrNominationClosed) {
		t.Fatalf("closed category suggestion: got %v, want closed error", err)
	}
	if err := db.upsertSuggestions([]NominationSuggestion{{Text: "open entry"}}, openCategoryID, user.ID); err != nil {
		t.Fatalf("open category should still accept suggestions: %v", err)
	}
	var existingSuggestionID int64
	if err := db.db.Get(&existingSuggestionID, `SELECT id FROM suggestions WHERE category_id = ?`, closedCategoryID); err != nil {
		t.Fatal(err)
	}
	if err := db.deleteSuggestion(existingSuggestionID, user.ID); !errors.Is(err, ErrNominationClosed) {
		t.Fatalf("closed category suggestion deletion: got %v, want closed error", err)
	}
}

func TestLockedCategoryAlwaysReportsNominationClosed(t *testing.T) {
	db := newTestDB(t)
	categoryID := addTestCategory(t, db, "Locked")
	if _, err := db.db.Exec(`UPDATE categories SET locked = 1 WHERE id = ?`, categoryID); err != nil {
		t.Fatal(err)
	}
	status, err := db.getCategoryNominationStatus(categoryID)
	if err != nil {
		t.Fatal(err)
	}
	if status.IsNominationOpen {
		t.Fatalf("locked category reported collection open: %+v", status)
	}
	status, err = db.setCategoryNominationOpen(categoryID, true)
	if err != nil {
		t.Fatalf("setting locked category open: %v", err)
	}
	if status.IsNominationOpen {
		t.Fatalf("locked category was opened by admin state update: %+v", status)
	}
}

func TestEntityIDsAcceptNumberAndStringJSON(t *testing.T) {
	var ids int64IDs
	if err := json.Unmarshal([]byte(`["12", 13]`), &ids); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual([]int64(ids), []int64{12, 13}) {
		t.Fatalf("unexpected decoded IDs: %v", ids)
	}
	var id int64ID
	if err := json.Unmarshal([]byte(`"14"`), &id); err != nil || id != 14 {
		t.Fatalf("unexpected decoded ID: %v, error: %v", id, err)
	}
}

func TestCORSMiddlewareRejectsForeignWritesAndAllowsConfiguredOrigin(t *testing.T) {
	t.Setenv("FRONTEND_ORIGIN", "")
	nextCalled := false
	handler := corsMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusNoContent)
	}), true)

	foreign := httptest.NewRequest(http.MethodPut, "/api/awards/categories/1/votes", strings.NewReader(`{}`))
	foreign.Header.Set("Origin", "https://attacker.example")
	foreignResponse := httptest.NewRecorder()
	handler.ServeHTTP(foreignResponse, foreign)
	if foreignResponse.Code != http.StatusForbidden || nextCalled {
		t.Fatalf("foreign write passed middleware: status=%d nextCalled=%v", foreignResponse.Code, nextCalled)
	}

	request := httptest.NewRequest(http.MethodOptions, "/api/awards/categories/1/votes", nil)
	request.Header.Set("Origin", "http://localhost:5173")
	request.Header.Set("Access-Control-Request-Method", "PUT")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent || response.Header().Get("Access-Control-Allow-Origin") != "http://localhost:5173" {
		t.Fatalf("configured CORS origin rejected: status=%d headers=%v", response.Code, response.Header())
	}

	pathOrigin := httptest.NewRequest(http.MethodOptions, "/api/awards/categories/1/votes", nil)
	pathOrigin.Header.Set("Origin", "http://localhost:5173/attacker")
	pathResponse := httptest.NewRecorder()
	handler.ServeHTTP(pathResponse, pathOrigin)
	if pathResponse.Code != http.StatusForbidden {
		t.Fatalf("origin containing a path was accepted: status=%d", pathResponse.Code)
	}
}
