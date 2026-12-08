package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jmoiron/sqlx"
)

var (
	ErrNominationClosed    = errors.New("nomination collection is closed")
	ErrCasesClosed         = errors.New("case submissions are closed")
	ErrNomineeNotFound     = errors.New("nominee not found")
	ErrNotAssigned         = errors.New("user is not assigned to this nominee")
	ErrVotingPhaseConflict = errors.New("invalid voting phase state")
	ErrNomineeFrozen       = errors.New("nominees cannot be changed after voting starts")
	ErrInvalidNomination   = errors.New("invalid nomination data")
)

const maxRequestBody = 1 << 20

type NominationStatus struct {
	IsVotingOpen bool `db:"cases_locked" json:"isVotingOpen"`
}

type CategoryNominationStatus struct {
	CategoryID       int64 `json:"categoryId"`
	IsNominationOpen bool  `json:"isNominationOpen"`
}

type NomineeInput struct {
	CategoryID      int64ID  `json:"categoryId"`
	Title           string   `json:"title"`
	Description     string   `json:"description"`
	ImageURLs       []string `json:"imageUrls"`
	AssignedUserIDs []string `json:"assignedUserIds"`
}

type int64ID int64

func (id *int64ID) UnmarshalJSON(data []byte) error {
	value, err := parseJSONID(data)
	if err != nil {
		return err
	}
	*id = int64ID(value)
	return nil
}

type int64IDs []int64

func (ids *int64IDs) UnmarshalJSON(data []byte) error {
	if strings.TrimSpace(string(data)) == "null" {
		*ids = nil
		return nil
	}
	var values []json.RawMessage
	if err := json.Unmarshal(data, &values); err != nil {
		return err
	}
	result := make([]int64, 0, len(values))
	for _, value := range values {
		id, err := parseJSONID(value)
		if err != nil {
			return err
		}
		result = append(result, id)
	}
	*ids = result
	return nil
}

func parseJSONID(data []byte) (int64, error) {
	data = []byte(strings.TrimSpace(string(data)))
	var value string
	if len(data) > 0 && data[0] == '"' {
		if err := json.Unmarshal(data, &value); err != nil {
			return 0, err
		}
	} else {
		value = string(data)
	}
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return 0, ErrInvalidNomination
	}
	return id, nil
}

type Nominee struct {
	ID              int64    `json:"id"`
	CategoryID      int64    `json:"categoryId"`
	Title           string   `json:"title"`
	Description     string   `json:"description"`
	ImageURLs       []string `json:"imageUrls"`
	AssignedUserIDs []string `json:"assignedUserIds"`
}

type NominationCaseInput struct {
	Text      string   `json:"text"`
	ImageURLs []string `json:"imageUrls"`
}

type NominationCase struct {
	ID        int64    `json:"id"`
	NomineeID int64    `json:"nomineeId"`
	Text      string   `json:"text"`
	ImageURLs []string `json:"imageUrls"`
}

type AssignedNominee struct {
	ID          int64           `json:"id"`
	CategoryID  int64           `json:"categoryId"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	ImageURLs   []string        `json:"imageUrls"`
	Category    PublicCategory  `json:"category"`
	MyCase      *NominationCase `json:"myCase"`
}

type BallotNominee struct {
	ID          int64            `json:"id"`
	CategoryID  int64            `json:"categoryId"`
	Title       string           `json:"title"`
	Description string           `json:"description"`
	ImageURLs   []string         `json:"imageUrls"`
	Cases       []NominationCase `json:"cases"`
}

type CategoryVotingPhase struct {
	Phase              int     `json:"phase"`
	IsOpen             bool    `json:"isOpen"`
	VotesPerPerson     int     `json:"votesPerPerson"`
	ExcludedNomineeIDs []int64 `json:"excludedNomineeIds"`
	MyVoteIDs          []int64 `json:"myVoteIds"`
}

type BallotCategory struct {
	Category PublicCategory      `json:"category"`
	Nominees []BallotNominee     `json:"nominees"`
	Voting   CategoryVotingPhase `json:"voting"`
}

type PublicCategory struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Order       int     `json:"order"`
	Description *string `json:"description,omitempty"`
}

func publicCategory(category *Category) PublicCategory {
	return PublicCategory{ID: category.ID, Name: category.Name, Order: category.Order, Description: category.Description}
}

type AdminCategoryVotingState struct {
	CategoryID         int64          `json:"categoryId"`
	Phase              int            `json:"phase"`
	IsOpen             bool           `json:"isOpen"`
	VotesPerPerson     int            `json:"votesPerPerson"`
	ExcludedNomineeIDs []int64        `json:"excludedNomineeIds"`
	VotesCast          int            `json:"votesCast"`
	NomineeVoteCounts  map[string]int `json:"nomineeVoteCounts"`
}

type nomineeRow struct {
	ID          int64  `db:"id"`
	CategoryID  int64  `db:"category_id"`
	Title       string `db:"title"`
	Description string `db:"description"`
	ImageURLs   string `db:"image_urls"`
}

type votingPhaseRow struct {
	ID             int64 `db:"id"`
	CategoryID     int64 `db:"category_id"`
	Phase          int   `db:"phase"`
	IsOpen         bool  `db:"is_open"`
	VotesPerPerson int   `db:"votes_per_person"`
}

type nomineeAssignmentsResponse struct {
	Assignments []AssignedNominee `json:"assignments"`
}

type ballotResponse struct {
	Categories []BallotCategory `json:"categories"`
}

type nomineesResponse struct {
	Nominees []Nominee `json:"nominees"`
}

type writeRateBucket struct {
	started time.Time
	count   int
}

var writeRateLimiter = struct {
	sync.Mutex
	buckets map[int64]writeRateBucket
}{buckets: make(map[int64]writeRateBucket)}

func allowNominationWrite(userID int64) bool {
	writeRateLimiter.Lock()
	defer writeRateLimiter.Unlock()
	now := time.Now()
	bucket := writeRateLimiter.buckets[userID]
	if now.Sub(bucket.started) >= time.Minute {
		bucket = writeRateBucket{started: now}
	}
	if bucket.count >= 120 {
		return false
	}
	bucket.count++
	writeRateLimiter.buckets[userID] = bucket
	if len(writeRateLimiter.buckets) > 10000 {
		for id, entry := range writeRateLimiter.buckets {
			if now.Sub(entry.started) >= time.Minute {
				delete(writeRateLimiter.buckets, id)
			}
		}
	}
	return true
}

func checkWriteRateLimit(w http.ResponseWriter, userID int64) bool {
	if allowNominationWrite(userID) {
		return true
	}
	http.Error(w, "too many writes; try again shortly", http.StatusTooManyRequests)
	return false
}

func corsMiddleware(next http.Handler, local bool) http.Handler {
	frontendOrigin := strings.TrimRight(strings.TrimSpace(os.Getenv("FRONTEND_ORIGIN")), "/")
	if frontendOrigin == "" && local {
		frontendOrigin = "http://localhost:5173"
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin == "" && isMutatingMethod(r.Method) {
			if referer, err := url.Parse(r.Header.Get("Referer")); err == nil && referer.IsAbs() {
				origin = referer.Scheme + "://" + referer.Host
			}
		}
		if origin != "" && !isTrustedOrigin(origin, r, frontendOrigin) {
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}
		if isMutatingMethod(r.Method) && origin == "" {
			http.Error(w, "origin required", http.StatusForbidden)
			return
		}
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Add("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Accept, Content-Type")
			w.Header().Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isMutatingMethod(method string) bool {
	return method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch || method == http.MethodDelete
}

func isTrustedOrigin(origin string, r *http.Request, frontendOrigin string) bool {
	parsed, ok := parseOrigin(origin)
	if !ok {
		return false
	}
	if frontendOrigin != "" {
		configuredOrigin, valid := parseOrigin(frontendOrigin)
		if valid && parsed.Scheme == configuredOrigin.Scheme && strings.EqualFold(parsed.Host, configuredOrigin.Host) {
			return true
		}
	}
	if !strings.EqualFold(parsed.Host, r.Host) {
		return false
	}
	expectedScheme := "http"
	if r.TLS != nil {
		expectedScheme = "https"
	}
	return parsed.Scheme == expectedScheme
}

func parseOrigin(value string) (*url.URL, bool) {
	parsed, err := url.Parse(value)
	if err != nil || !parsed.IsAbs() || parsed.Host == "" || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, false
	}
	return parsed, true
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("multiple JSON values")
		}
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		http.Error(w, "failed to encode response", http.StatusInternalServerError)
	}
}

func authenticatedUserID(w http.ResponseWriter, r *http.Request, a *AuthStruct) (int64, bool) {
	userID, err := a.checkAndGetIDAuth(r)
	if err != nil {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return 0, false
	}
	return userID, true
}

func adminUserID(w http.ResponseWriter, r *http.Request, a *AuthStruct) (int64, bool) {
	userID, ok := authenticatedUserID(w, r, a)
	if !ok {
		return 0, false
	}
	user, err := a.db.getUserByID(userID)
	if err != nil {
		http.Error(w, "failed to validate administrator", http.StatusInternalServerError)
		return 0, false
	}
	if user == nil || !a.discordClient.hasAdminRole(r.Context(), user.DiscordID) {
		http.Error(w, "administrator access required", http.StatusForbidden)
		return 0, false
	}
	return userID, true
}

func parseID(value string) (int64, error) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return 0, ErrInvalidNomination
	}
	return id, nil
}

func validateImageURLs(values []string) ([]string, error) {
	if len(values) > 10 {
		return nil, ErrInvalidNomination
	}
	cleaned := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || len(value) > 2048 {
			return nil, ErrInvalidNomination
		}
		parsed, err := url.Parse(value)
		if err != nil || !parsed.IsAbs() || parsed.Host == "" || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return nil, ErrInvalidNomination
		}
		cleaned = append(cleaned, value)
	}
	return cleaned, nil
}

func encodeStrings(values []string) string {
	encoded, _ := json.Marshal(values)
	return string(encoded)
}

func decodeStrings(encoded string) []string {
	values := []string{}
	if encoded != "" {
		_ = json.Unmarshal([]byte(encoded), &values)
	}
	if values == nil {
		return []string{}
	}
	return values
}

func getNominationStatus(q sqlx.Ext) (NominationStatus, error) {
	var status NominationStatus
	err := sqlx.Get(q, &status, `SELECT cases_locked FROM nomination_settings WHERE id = 1`)
	return status, err
}

func (db *DB) getNominationStatus() (NominationStatus, error) {
	return getNominationStatus(db.db)
}

func getCategoryNominationStatus(q sqlx.Ext, categoryID int64) (CategoryNominationStatus, error) {
	category, err := getCategory(q, categoryID)
	if err != nil {
		return CategoryNominationStatus{}, err
	}
	status := CategoryNominationStatus{CategoryID: categoryID, IsNominationOpen: true}
	var configuredOpen bool
	err = sqlx.Get(q, &configuredOpen, `SELECT is_open FROM category_nomination_settings WHERE category_id = ?`, categoryID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return CategoryNominationStatus{}, err
	}
	if err == nil {
		status.IsNominationOpen = configuredOpen
	}
	var hasVotingStarted bool
	if err := sqlx.Get(q, &hasVotingStarted, `SELECT EXISTS(SELECT 1 FROM voting_phases WHERE category_id = ?)`, categoryID); err != nil {
		return CategoryNominationStatus{}, err
	}
	status.IsNominationOpen = status.IsNominationOpen && !category.Locked && !hasVotingStarted
	return status, nil
}

func (db *DB) getCategoryNominationStatus(categoryID int64) (CategoryNominationStatus, error) {
	return getCategoryNominationStatus(db.db, categoryID)
}

func (db *DB) setCategoryNominationOpen(categoryID int64, open bool) (CategoryNominationStatus, error) {
	var status CategoryNominationStatus
	err := db.withTx(func(tx *sqlx.Tx) error {
		category, err := getCategory(tx, categoryID)
		if err != nil {
			return err
		}
		var hasVotingStarted bool
		if err := sqlx.Get(tx, &hasVotingStarted, `SELECT EXISTS(SELECT 1 FROM voting_phases WHERE category_id = ?)`, categoryID); err != nil {
			return err
		}
		if open && hasVotingStarted {
			return ErrNominationClosed
		}
		open = open && !category.Locked
		if _, err := tx.Exec(`INSERT INTO category_nomination_settings (category_id, is_open) VALUES (?, ?)
			ON CONFLICT(category_id) DO UPDATE SET is_open = excluded.is_open`, categoryID, open); err != nil {
			return err
		}
		status, err = getCategoryNominationStatus(tx, categoryID)
		return err
	})
	if err != nil {
		return CategoryNominationStatus{}, err
	}
	return status, nil
}

func (db *DB) listMyAssignments(userID int64) ([]AssignedNominee, error) {
	rows := []nomineeRow{}
	err := db.db.Select(&rows, `SELECT n.id, n.category_id, n.title, n.description, n.image_urls
		FROM nominees n JOIN nominee_assignments a ON a.nominee_id = n.id
		WHERE a.user_id = ? ORDER BY n.category_id, n.id`, userID)
	if err != nil {
		return nil, err
	}
	assignments := make([]AssignedNominee, 0, len(rows))
	for _, row := range rows {
		category, err := getCategory(db.db, row.CategoryID)
		if err != nil {
			return nil, err
		}
		entry := AssignedNominee{
			ID: row.ID, CategoryID: row.CategoryID, Title: row.Title,
			Description: row.Description, ImageURLs: decodeStrings(row.ImageURLs),
			Category: publicCategory(category),
		}
		var caseRow struct {
			ID        int64  `db:"id"`
			NomineeID int64  `db:"nominee_id"`
			Text      string `db:"text"`
			ImageURLs string `db:"image_urls"`
		}
		err = db.db.Get(&caseRow, `SELECT id, nominee_id, text, image_urls FROM nomination_cases WHERE nominee_id = ? AND author_user_id = ?`, row.ID, userID)
		if err == nil {
			entry.MyCase = &NominationCase{ID: caseRow.ID, NomineeID: caseRow.NomineeID, Text: caseRow.Text, ImageURLs: decodeStrings(caseRow.ImageURLs)}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		assignments = append(assignments, entry)
	}
	return assignments, nil
}

func (db *DB) saveMyCase(userID, nomineeID int64, input NominationCaseInput) error {
	return db.withTx(func(tx *sqlx.Tx) error {
		status, err := getNominationStatus(tx)
		if err != nil {
			return err
		}
		if status.IsVotingOpen {
			return ErrCasesClosed
		}
		var assigned bool
		err = sqlx.Get(tx, &assigned, `SELECT EXISTS(SELECT 1 FROM nominee_assignments WHERE nominee_id = ? AND user_id = ?)`, nomineeID, userID)
		if err != nil {
			return err
		}
		if !assigned {
			var exists bool
			if err := sqlx.Get(tx, &exists, `SELECT EXISTS(SELECT 1 FROM nominees WHERE id = ?)`, nomineeID); err != nil {
				return err
			}
			if !exists {
				return ErrNomineeNotFound
			}
			return ErrNotAssigned
		}
		_, err = tx.Exec(`INSERT INTO nomination_cases (nominee_id, author_user_id, text, image_urls, updated_at)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(nominee_id, author_user_id) DO UPDATE SET text = excluded.text, image_urls = excluded.image_urls, updated_at = excluded.updated_at`,
			nomineeID, userID, input.Text, encodeStrings(input.ImageURLs), time.Now())
		return err
	})
}

func (db *DB) listNominees(categoryID int64) ([]Nominee, error) {
	if _, err := getCategory(db.db, categoryID); err != nil {
		return nil, err
	}
	rows := []nomineeRow{}
	if err := db.db.Select(&rows, `SELECT id, category_id, title, description, image_urls FROM nominees WHERE category_id = ? ORDER BY id`, categoryID); err != nil {
		return nil, err
	}
	nominees := make([]Nominee, 0, len(rows))
	for _, row := range rows {
		assignedUserIDs := []string{}
		if err := db.db.Select(&assignedUserIDs, `SELECT u.discord_id FROM nominee_assignments a JOIN users u ON u.id = a.user_id WHERE a.nominee_id = ? ORDER BY u.discord_id`, row.ID); err != nil {
			return nil, err
		}
		nominees = append(nominees, Nominee{
			ID: row.ID, CategoryID: row.CategoryID, Title: row.Title, Description: row.Description,
			ImageURLs: decodeStrings(row.ImageURLs), AssignedUserIDs: assignedUserIDs,
		})
	}
	return nominees, nil
}

func (db *DB) upsertNominee(id *int64, input NomineeInput) error {
	return db.withTx(func(tx *sqlx.Tx) error {
		if _, err := getCategory(tx, int64(input.CategoryID)); err != nil {
			return err
		}
		if id != nil {
			var existingCategoryID int64
			if err := sqlx.Get(tx, &existingCategoryID, `SELECT category_id FROM nominees WHERE id = ?`, *id); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return ErrNomineeNotFound
				}
				return err
			}
			if existingCategoryID != int64(input.CategoryID) {
				return ErrInvalidNomination
			}
			var phaseCount int
			if err := sqlx.Get(tx, &phaseCount, `SELECT COUNT(*) FROM voting_phases WHERE category_id = ?`, existingCategoryID); err != nil {
				return err
			}
			if phaseCount > 0 {
				return ErrNomineeFrozen
			}
		}

		assignedUserIDs := make([]int64, 0, len(input.AssignedUserIDs))
		seen := make(map[string]struct{}, len(input.AssignedUserIDs))
		for _, discordID := range input.AssignedUserIDs {
			discordID = strings.TrimSpace(discordID)
			if discordID == "" {
				return ErrInvalidNomination
			}
			if _, ok := seen[discordID]; ok {
				continue
			}
			seen[discordID] = struct{}{}
			var userID int64
			if err := sqlx.Get(tx, &userID, `SELECT id FROM users WHERE discord_id = ?`, discordID); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return ErrInvalidNomination
				}
				return err
			}
			var eligible bool
			if err := sqlx.Get(tx, &eligible, `SELECT EXISTS(SELECT 1 FROM suggestions WHERE category_id = ? AND nominator_id = ?)`, int64(input.CategoryID), userID); err != nil {
				return err
			}
			if !eligible {
				return ErrInvalidNomination
			}
			assignedUserIDs = append(assignedUserIDs, userID)
		}

		var nomineeID int64
		if id == nil {
			result, err := tx.Exec(`INSERT INTO nominees (category_id, title, description, image_urls) VALUES (?, ?, ?, ?)`, int64(input.CategoryID), input.Title, input.Description, encodeStrings(input.ImageURLs))
			if err != nil {
				return err
			}
			nomineeID, err = result.LastInsertId()
			if err != nil {
				return err
			}
		} else {
			nomineeID = *id
			if _, err := tx.Exec(`UPDATE nominees SET title = ?, description = ?, image_urls = ? WHERE id = ?`, input.Title, input.Description, encodeStrings(input.ImageURLs), nomineeID); err != nil {
				return err
			}
			if _, err := tx.Exec(`DELETE FROM nominee_assignments WHERE nominee_id = ?`, nomineeID); err != nil {
				return err
			}
		}
		for _, userID := range assignedUserIDs {
			if _, err := tx.Exec(`INSERT INTO nominee_assignments (nominee_id, user_id) VALUES (?, ?)`, nomineeID, userID); err != nil {
				return err
			}
		}
		return nil
	})
}

func (db *DB) deleteNominee(nomineeID int64) error {
	return db.withTx(func(tx *sqlx.Tx) error {
		var categoryID int64
		if err := sqlx.Get(tx, &categoryID, `SELECT category_id FROM nominees WHERE id = ?`, nomineeID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNomineeNotFound
			}
			return err
		}
		var hasHistory bool
		if err := sqlx.Get(tx, &hasHistory, `SELECT EXISTS(SELECT 1 FROM voting_phases WHERE category_id = ?) OR EXISTS(SELECT 1 FROM voting_selections WHERE nominee_id = ?) OR EXISTS(SELECT 1 FROM voting_phase_exclusions WHERE nominee_id = ?)`, categoryID, nomineeID, nomineeID); err != nil {
			return err
		}
		if hasHistory {
			return ErrNomineeFrozen
		}
		_, err := tx.Exec(`DELETE FROM nominees WHERE id = ?`, nomineeID)
		return err
	})
}

func currentVotingPhase(q sqlx.Ext, categoryID int64) (votingPhaseRow, error) {
	var phase votingPhaseRow
	err := sqlx.Get(q, &phase, `SELECT id, category_id, phase, is_open, votes_per_person FROM voting_phases WHERE category_id = ? ORDER BY phase DESC LIMIT 1`, categoryID)
	return phase, err
}

func (db *DB) categoryVotingState(categoryID int64) (AdminCategoryVotingState, error) {
	if _, err := getCategory(db.db, categoryID); err != nil {
		return AdminCategoryVotingState{}, err
	}
	state := AdminCategoryVotingState{
		CategoryID: categoryID, ExcludedNomineeIDs: []int64{}, NomineeVoteCounts: map[string]int{},
	}
	var nomineeIDs []int64
	if err := db.db.Select(&nomineeIDs, `SELECT id FROM nominees WHERE category_id = ? ORDER BY id`, categoryID); err != nil {
		return state, err
	}
	for _, nomineeID := range nomineeIDs {
		state.NomineeVoteCounts[strconv.FormatInt(nomineeID, 10)] = 0
	}
	phase, err := currentVotingPhase(db.db, categoryID)
	if errors.Is(err, sql.ErrNoRows) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	state.Phase = phase.Phase
	state.IsOpen = phase.IsOpen
	state.VotesPerPerson = phase.VotesPerPerson
	if err := db.db.Select(&state.ExcludedNomineeIDs, `SELECT nominee_id FROM voting_phase_exclusions WHERE phase_id = ? ORDER BY nominee_id`, phase.ID); err != nil {
		return state, err
	}
	if state.ExcludedNomineeIDs == nil {
		state.ExcludedNomineeIDs = []int64{}
	}
	if err := sqlx.Get(db.db, &state.VotesCast, `SELECT COUNT(*) FROM voting_ballots WHERE phase_id = ?`, phase.ID); err != nil {
		return state, err
	}
	var tallies []struct {
		NomineeID int64 `db:"nominee_id"`
		Count     int   `db:"vote_count"`
	}
	if err := db.db.Select(&tallies, `SELECT nominee_id, COUNT(*) AS vote_count FROM voting_selections WHERE phase_id = ? GROUP BY nominee_id`, phase.ID); err != nil {
		return state, err
	}
	for _, tally := range tallies {
		state.NomineeVoteCounts[strconv.FormatInt(tally.NomineeID, 10)] = tally.Count
	}
	return state, nil
}

func (db *DB) startVotingPhase(categoryID int64, votesPerPerson int, excludedNomineeIDs []int64) error {
	return db.withTx(func(tx *sqlx.Tx) error {
		if _, err := getCategory(tx, categoryID); err != nil {
			return err
		}
		phase, err := currentVotingPhase(tx, categoryID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil && phase.IsOpen {
			return ErrVotingPhaseConflict
		}
		var nomineeIDs []int64
		if err := tx.Select(&nomineeIDs, `SELECT id FROM nominees WHERE category_id = ? ORDER BY id`, categoryID); err != nil {
			return err
		}
		seen := make(map[int64]struct{}, len(excludedNomineeIDs))
		for _, nomineeID := range excludedNomineeIDs {
			if _, ok := seen[nomineeID]; ok {
				return ErrInvalidNomination
			}
			seen[nomineeID] = struct{}{}
			if !slicesContainsID(nomineeIDs, nomineeID) {
				return ErrInvalidNomination
			}
		}
		eligibleCount := len(nomineeIDs) - len(seen)
		if votesPerPerson <= 0 || eligibleCount <= 0 || votesPerPerson > eligibleCount {
			return ErrInvalidNomination
		}
		nextPhase := 1
		if err == nil {
			nextPhase = phase.Phase + 1
		}
		result, err := tx.Exec(`INSERT INTO voting_phases (category_id, phase, is_open, votes_per_person) VALUES (?, ?, 1, ?)`, categoryID, nextPhase, votesPerPerson)
		if err != nil {
			return err
		}
		phaseID, err := result.LastInsertId()
		if err != nil {
			return err
		}
		for nomineeID := range seen {
			if _, err := tx.Exec(`INSERT INTO voting_phase_exclusions (phase_id, nominee_id) VALUES (?, ?)`, phaseID, nomineeID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`INSERT INTO category_nomination_settings (category_id, is_open) VALUES (?, 0)
			ON CONFLICT(category_id) DO UPDATE SET is_open = 0`, categoryID); err != nil {
			return err
		}
		_, err = tx.Exec(`UPDATE nomination_settings SET cases_locked = 1 WHERE id = 1`)
		return err
	})
}

func (db *DB) endVotingPhase(categoryID int64) error {
	return db.withTx(func(tx *sqlx.Tx) error {
		phase, err := currentVotingPhase(tx, categoryID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrVotingPhaseConflict
		}
		if err != nil {
			return err
		}
		if !phase.IsOpen {
			return ErrVotingPhaseConflict
		}
		_, err = tx.Exec(`UPDATE voting_phases SET is_open = 0 WHERE id = ? AND is_open = 1`, phase.ID)
		return err
	})
}

func (db *DB) resetCategoryState(categoryID int64) error {
	return db.withTx(func(tx *sqlx.Tx) error {
		if _, err := getCategory(tx, categoryID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM voting_selections WHERE phase_id IN (SELECT id FROM voting_phases WHERE category_id = ?)`, categoryID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM voting_ballots WHERE phase_id IN (SELECT id FROM voting_phases WHERE category_id = ?)`, categoryID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM voting_phase_exclusions WHERE phase_id IN (SELECT id FROM voting_phases WHERE category_id = ?)`, categoryID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM voting_phases WHERE category_id = ?`, categoryID); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO category_nomination_settings (category_id, is_open) VALUES (?, 1)
			ON CONFLICT(category_id) DO UPDATE SET is_open = 1`, categoryID); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE nomination_settings SET cases_locked = CASE
			WHEN EXISTS(SELECT 1 FROM voting_phases) THEN 1 ELSE 0 END WHERE id = 1`)
		return err
	})
}

func slicesContainsID(values []int64, target int64) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func (db *DB) replaceMyVotes(userID, categoryID int64, nomineeIDs []int64) error {
	return db.withTx(func(tx *sqlx.Tx) error {
		phase, err := currentVotingPhase(tx, categoryID)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && !phase.IsOpen) {
			return ErrVotingPhaseConflict
		}
		if err != nil {
			return err
		}
		if len(nomineeIDs) == 0 || len(nomineeIDs) > phase.VotesPerPerson {
			return ErrInvalidNomination
		}
		seen := make(map[int64]struct{}, len(nomineeIDs))
		for _, nomineeID := range nomineeIDs {
			if _, duplicate := seen[nomineeID]; duplicate {
				return ErrInvalidNomination
			}
			seen[nomineeID] = struct{}{}
			var eligible bool
			if err := sqlx.Get(tx, &eligible, `SELECT EXISTS(
				SELECT 1 FROM nominees n
				WHERE n.id = ? AND n.category_id = ?
				AND NOT EXISTS (SELECT 1 FROM voting_phase_exclusions e WHERE e.phase_id = ? AND e.nominee_id = n.id)
			)`, nomineeID, categoryID, phase.ID); err != nil {
				return err
			}
			if !eligible {
				return ErrInvalidNomination
			}
		}
		if _, err := tx.Exec(`INSERT INTO voting_ballots (phase_id, user_id) VALUES (?, ?) ON CONFLICT(phase_id, user_id) DO NOTHING`, phase.ID, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM voting_selections WHERE phase_id = ? AND user_id = ?`, phase.ID, userID); err != nil {
			return err
		}
		for nomineeID := range seen {
			if _, err := tx.Exec(`INSERT INTO voting_selections (phase_id, user_id, nominee_id) VALUES (?, ?, ?)`, phase.ID, userID, nomineeID); err != nil {
				return err
			}
		}
		return nil
	})
}

func (db *DB) getBallot(userID int64) ([]BallotCategory, error) {
	categories, err := db.getCategories()
	if err != nil {
		return nil, err
	}
	result := make([]BallotCategory, 0, len(categories))
	for _, category := range categories {
		rows := []nomineeRow{}
		if err := db.db.Select(&rows, `SELECT id, category_id, title, description, image_urls FROM nominees WHERE category_id = ? ORDER BY id`, category.ID); err != nil {
			return nil, err
		}
		nomineeList := make([]BallotNominee, 0, len(rows))
		for _, row := range rows {
			var cases []struct {
				ID        int64  `db:"id"`
				NomineeID int64  `db:"nominee_id"`
				Text      string `db:"text"`
				ImageURLs string `db:"image_urls"`
			}
			if err := db.db.Select(&cases, `SELECT id, nominee_id, text, image_urls FROM nomination_cases WHERE nominee_id = ? ORDER BY id`, row.ID); err != nil {
				return nil, err
			}
			caseList := make([]NominationCase, 0, len(cases))
			for _, entry := range cases {
				caseList = append(caseList, NominationCase{ID: entry.ID, NomineeID: entry.NomineeID, Text: entry.Text, ImageURLs: decodeStrings(entry.ImageURLs)})
			}
			nomineeList = append(nomineeList, BallotNominee{
				ID: row.ID, CategoryID: row.CategoryID, Title: row.Title, Description: row.Description,
				ImageURLs: decodeStrings(row.ImageURLs), Cases: caseList,
			})
		}

		voting := CategoryVotingPhase{ExcludedNomineeIDs: []int64{}, MyVoteIDs: []int64{}}
		phase, phaseErr := currentVotingPhase(db.db, category.ID)
		if phaseErr != nil && !errors.Is(phaseErr, sql.ErrNoRows) {
			return nil, phaseErr
		}
		if phaseErr == nil {
			voting.Phase = phase.Phase
			voting.IsOpen = phase.IsOpen
			voting.VotesPerPerson = phase.VotesPerPerson
			if err := db.db.Select(&voting.ExcludedNomineeIDs, `SELECT nominee_id FROM voting_phase_exclusions WHERE phase_id = ? ORDER BY nominee_id`, phase.ID); err != nil {
				return nil, err
			}
			if voting.ExcludedNomineeIDs == nil {
				voting.ExcludedNomineeIDs = []int64{}
			}
			if err := db.db.Select(&voting.MyVoteIDs, `SELECT nominee_id FROM voting_selections WHERE phase_id = ? AND user_id = ? ORDER BY nominee_id`, phase.ID, userID); err != nil {
				return nil, err
			}
		}
		result = append(result, BallotCategory{Category: publicCategory(&category), Nominees: nomineeList, Voting: voting})
	}
	return result, nil
}

func sendDBError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrCategoryNotFound), errors.Is(err, ErrNomineeNotFound), errors.Is(err, ErrNotAssigned):
		http.Error(w, "resource not found", http.StatusNotFound)
	case errors.Is(err, ErrNominationClosed), errors.Is(err, ErrCasesClosed), errors.Is(err, ErrVotingPhaseConflict), errors.Is(err, ErrNomineeFrozen):
		http.Error(w, "request conflicts with the current season state", http.StatusConflict)
	case errors.Is(err, ErrInvalidNomination), errors.Is(err, ErrCategoryLocked), errors.Is(err, ErrTooManySuggestions):
		http.Error(w, "request validation failed", http.StatusUnprocessableEntity)
	default:
		http.Error(w, "request could not be completed", http.StatusInternalServerError)
	}
}

func (a *AuthStruct) handleNominationStatus(w http.ResponseWriter, r *http.Request) {
	if _, ok := authenticatedUserID(w, r, a); !ok {
		return
	}
	status, err := a.db.getNominationStatus()
	if err != nil {
		http.Error(w, "failed to read nomination status", http.StatusInternalServerError)
		return
	}
	writeJSON(w, status)
}

func (a *AuthStruct) handleCategoryNominationStatus(w http.ResponseWriter, r *http.Request) {
	if _, ok := authenticatedUserID(w, r, a); !ok {
		return
	}
	categoryID, err := parseID(r.PathValue("categoryId"))
	if err != nil {
		http.Error(w, "invalid category ID", http.StatusBadRequest)
		return
	}
	status, err := a.db.getCategoryNominationStatus(categoryID)
	if err != nil {
		sendDBError(w, err)
		return
	}
	writeJSON(w, status)
}

func (a *AuthStruct) handleMineCases(w http.ResponseWriter, r *http.Request) {
	userID, ok := authenticatedUserID(w, r, a)
	if !ok {
		return
	}
	assignments, err := a.db.listMyAssignments(userID)
	if err != nil {
		http.Error(w, "failed to read assignments", http.StatusInternalServerError)
		return
	}
	writeJSON(w, nomineeAssignmentsResponse{Assignments: assignments})
}

func (a *AuthStruct) addMineCases(w http.ResponseWriter, r *http.Request) {
	userID, ok := authenticatedUserID(w, r, a)
	if !ok {
		return
	}
	if !checkWriteRateLimit(w, userID) {
		return
	}
	nomineeID, err := parseID(r.PathValue("nomineeId"))
	if err != nil {
		http.Error(w, "invalid nominee ID", http.StatusBadRequest)
		return
	}
	var input NominationCaseInput
	if err := decodeJSON(w, r, &input); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if input.ImageURLs == nil {
		http.Error(w, "imageUrls must be an array", http.StatusBadRequest)
		return
	}
	input.Text = strings.TrimSpace(input.Text)
	if utf8.RuneCountInString(input.Text) < 1 || utf8.RuneCountInString(input.Text) > 500 {
		http.Error(w, "case text must contain 1–500 characters", http.StatusUnprocessableEntity)
		return
	}
	input.ImageURLs, err = validateImageURLs(input.ImageURLs)
	if err != nil {
		http.Error(w, "image URLs must be absolute http or https URLs", http.StatusUnprocessableEntity)
		return
	}
	if err := a.db.saveMyCase(userID, nomineeID, input); err != nil {
		sendDBError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *AuthStruct) handleBallot(w http.ResponseWriter, r *http.Request) {
	userID, ok := authenticatedUserID(w, r, a)
	if !ok {
		return
	}
	categories, err := a.db.getBallot(userID)
	if err != nil {
		http.Error(w, "failed to read ballot", http.StatusInternalServerError)
		return
	}
	writeJSON(w, ballotResponse{Categories: categories})
}

func (a *AuthStruct) handleCategoryVotes(w http.ResponseWriter, r *http.Request) {
	userID, ok := authenticatedUserID(w, r, a)
	if !ok {
		return
	}
	if !checkWriteRateLimit(w, userID) {
		return
	}
	categoryID, err := parseID(r.PathValue("categoryId"))
	if err != nil {
		http.Error(w, "invalid category ID", http.StatusBadRequest)
		return
	}
	var request struct {
		NomineeIDs int64IDs `json:"nomineeIds"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if request.NomineeIDs == nil {
		http.Error(w, "nomineeIds must be an array", http.StatusBadRequest)
		return
	}
	if err := a.db.replaceMyVotes(userID, categoryID, []int64(request.NomineeIDs)); err != nil {
		sendDBError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *AuthStruct) handleAdminNominees(w http.ResponseWriter, r *http.Request) {
	if _, ok := adminUserID(w, r, a); !ok {
		return
	}
	categoryID, err := parseID(r.URL.Query().Get("categoryId"))
	if err != nil {
		http.Error(w, "invalid category ID", http.StatusBadRequest)
		return
	}
	nominees, err := a.db.listNominees(categoryID)
	if err != nil {
		sendDBError(w, err)
		return
	}
	writeJSON(w, nomineesResponse{Nominees: nominees})
}

func (a *AuthStruct) handleAdminNomineeUpsert(w http.ResponseWriter, r *http.Request) {
	userID, ok := adminUserID(w, r, a)
	if !ok {
		return
	}
	if !checkWriteRateLimit(w, userID) {
		return
	}
	var request struct {
		ID      *int64ID     `json:"id"`
		Nominee NomineeInput `json:"nominee"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	request.Nominee.Title = strings.TrimSpace(request.Nominee.Title)
	request.Nominee.Description = strings.TrimSpace(request.Nominee.Description)
	if request.ID != nil && *request.ID <= 0 || request.Nominee.CategoryID <= 0 || request.Nominee.Title == "" || utf8.RuneCountInString(request.Nominee.Title) > 250 || utf8.RuneCountInString(request.Nominee.Description) > 5000 || request.Nominee.ImageURLs == nil || request.Nominee.AssignedUserIDs == nil {
		http.Error(w, "invalid nominee data", http.StatusUnprocessableEntity)
		return
	}
	imageURLs, err := validateImageURLs(request.Nominee.ImageURLs)
	if err != nil {
		http.Error(w, "image URLs must be absolute http or https URLs", http.StatusUnprocessableEntity)
		return
	}
	request.Nominee.ImageURLs = imageURLs
	var nomineeID *int64
	if request.ID != nil {
		id := int64(*request.ID)
		nomineeID = &id
	}
	if err := a.db.upsertNominee(nomineeID, request.Nominee); err != nil {
		sendDBError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *AuthStruct) handleAdminNomineeDelete(w http.ResponseWriter, r *http.Request) {
	userID, ok := adminUserID(w, r, a)
	if !ok {
		return
	}
	if !checkWriteRateLimit(w, userID) {
		return
	}
	nomineeID, err := parseID(r.URL.Query().Get("id"))
	if err != nil {
		http.Error(w, "invalid nominee ID", http.StatusBadRequest)
		return
	}
	if err := a.db.deleteNominee(nomineeID); err != nil {
		sendDBError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *AuthStruct) handleAdminCategoryNominationState(w http.ResponseWriter, r *http.Request) {
	userID, ok := adminUserID(w, r, a)
	if !ok {
		return
	}
	if !checkWriteRateLimit(w, userID) {
		return
	}
	categoryID, err := parseID(r.PathValue("categoryId"))
	if err != nil {
		http.Error(w, "invalid category ID", http.StatusBadRequest)
		return
	}
	var request struct {
		IsNominationOpen *bool `json:"isNominationOpen"`
	}
	if err := decodeJSON(w, r, &request); err != nil || request.IsNominationOpen == nil {
		http.Error(w, "isNominationOpen must be a boolean", http.StatusBadRequest)
		return
	}
	status, err := a.db.setCategoryNominationOpen(categoryID, *request.IsNominationOpen)
	if err != nil {
		sendDBError(w, err)
		return
	}
	writeJSON(w, status)
}

func (a *AuthStruct) handleAdminCategoryReset(w http.ResponseWriter, r *http.Request) {
	userID, ok := adminUserID(w, r, a)
	if !ok {
		return
	}
	if !checkWriteRateLimit(w, userID) {
		return
	}
	categoryID, err := parseID(r.PathValue("categoryId"))
	if err != nil {
		http.Error(w, "invalid category ID", http.StatusBadRequest)
		return
	}
	if err := a.db.resetCategoryState(categoryID); err != nil {
		sendDBError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *AuthStruct) handleAdminCategoryVoting(w http.ResponseWriter, r *http.Request) {
	if _, ok := adminUserID(w, r, a); !ok {
		return
	}
	categoryID, err := parseID(r.PathValue("categoryId"))
	if err != nil {
		http.Error(w, "invalid category ID", http.StatusBadRequest)
		return
	}
	state, err := a.db.categoryVotingState(categoryID)
	if err != nil {
		sendDBError(w, err)
		return
	}
	writeJSON(w, state)
}

func (a *AuthStruct) handleAdminStartVotingPhase(w http.ResponseWriter, r *http.Request) {
	userID, ok := adminUserID(w, r, a)
	if !ok {
		return
	}
	if !checkWriteRateLimit(w, userID) {
		return
	}
	categoryID, err := parseID(r.PathValue("categoryId"))
	if err != nil {
		http.Error(w, "invalid category ID", http.StatusBadRequest)
		return
	}
	var request struct {
		VotesPerPerson     int      `json:"votesPerPerson"`
		ExcludedNomineeIDs int64IDs `json:"excludedNomineeIds"`
	}
	if err := decodeJSON(w, r, &request); err != nil || request.ExcludedNomineeIDs == nil {
		http.Error(w, "invalid voting phase request", http.StatusBadRequest)
		return
	}
	if err := a.db.startVotingPhase(categoryID, request.VotesPerPerson, []int64(request.ExcludedNomineeIDs)); err != nil {
		sendDBError(w, err)
		return
	}
	state, err := a.db.categoryVotingState(categoryID)
	if err != nil {
		http.Error(w, "failed to read voting phase", http.StatusInternalServerError)
		return
	}
	writeJSON(w, state)
}

func (a *AuthStruct) handleAdminEndVotingPhase(w http.ResponseWriter, r *http.Request) {
	userID, ok := adminUserID(w, r, a)
	if !ok {
		return
	}
	if !checkWriteRateLimit(w, userID) {
		return
	}
	categoryID, err := parseID(r.PathValue("categoryId"))
	if err != nil {
		http.Error(w, "invalid category ID", http.StatusBadRequest)
		return
	}
	var request struct {
		IsOpen *bool `json:"isOpen"`
	}
	if err := decodeJSON(w, r, &request); err != nil || request.IsOpen == nil || *request.IsOpen {
		http.Error(w, "only closing a voting phase is supported", http.StatusBadRequest)
		return
	}
	if err := a.db.endVotingPhase(categoryID); err != nil {
		sendDBError(w, err)
		return
	}
	state, err := a.db.categoryVotingState(categoryID)
	if err != nil {
		http.Error(w, "failed to read voting phase", http.StatusInternalServerError)
		return
	}
	writeJSON(w, state)
}
