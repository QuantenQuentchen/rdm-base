import api from './client'
import config from '../config'
import type {
  Category,
  CategorySuggestionsResponse,
  AssignedNominee,
  BallotCategory,
  CategoryNominationStatus,
  EntityId,
  ListPayload,
  NominationCaseInput,
  NominationStatus,
  NominationSuggestionRich,
  Suggestion,
  SuggestionDraft,
} from '../types'
import type { RequestOptions } from './client'

export const awardsApi = {
  listCategories(options?: RequestOptions) {
    return api.get<ListPayload<Category>>(config.endpoints.categories, options)
  },

  getNominationStatus(options?: RequestOptions) {
    return api.get<NominationStatus>(config.endpoints.nominationStatus, options)
  },

  getCategoryNominationStatus(categoryId: EntityId, options?: RequestOptions) {
    return api.get<CategoryNominationStatus>(config.endpoints.categoryNominationStatus(categoryId), options)
  },

  /** Every suggestion the signed-in user has made, across all categories. */
  listMySuggestions(options?: RequestOptions) {
    return api.get<ListPayload<Suggestion>>(config.endpoints.mySuggestions, options)
  },

  listCategorySuggestions(categoryId: EntityId, options?: RequestOptions) {
    return api.get<CategorySuggestionsResponse | NominationSuggestionRich[]>(
      config.endpoints.categorySuggestions(categoryId),
      options,
    )
  },

  /**
   * Replace the user's full set of suggestions for one category. Existing
   * rows carry their id so the backend can keep them stable; new rows omit
   * it. `id !== null`, not truthiness — a numeric id of 0 is still a real id.
   */
  saveCategorySuggestions(categoryId: EntityId, entries: SuggestionDraft[], options?: RequestOptions) {
    return api.put<ListPayload<Suggestion>>(
      config.endpoints.categorySuggestions(categoryId),
      { suggestions: entries.map(({ id, text }) => (id !== null ? { id, text } : { text })) },
      options,
    )
  },

  listMyAssignedNominees(options?: RequestOptions) {
    return api.get<ListPayload<AssignedNominee>>(config.endpoints.assignedNominees, options)
  },

  saveMyCase(nomineeId: EntityId, entry: NominationCaseInput, options?: RequestOptions) {
    return api.put<void>(config.endpoints.nomineeCase(nomineeId), entry, options)
  },

  getBallot(options?: RequestOptions) {
    return api.get<ListPayload<BallotCategory>>(config.endpoints.ballot, options)
  },

  castVotes(categoryId: EntityId, nomineeIds: EntityId[], options?: RequestOptions) {
    return api.put<void>(config.endpoints.categoryVote(categoryId), { nomineeIds }, options)
  },
}

export default awardsApi
