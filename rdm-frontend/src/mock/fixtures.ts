import type { Category, NominationCase, Nominee, Suggestion, User } from '../types'

export const mockUser: User = {
  id: '208412739182465024',
  displayName: 'Mara Quill',
  username: 'maraquill',
  avatarUrl: null,
  roles: ['voter'],
}

export const mockCategories: Category[] = [
  {
    id: 'goty',
    order: 1,
    name: 'Game of the Year',
    description: 'The single finest game of the season, judged across every discipline.',
    criteria: 'Any title released between 1 January and 30 November. Re-releases are not eligible.',
    maxSuggestions: 3,
  },
  {
    id: 'direction',
    order: 2,
    name: 'Outstanding Direction',
    description: 'For the creative vision that held an entire production together.',
    criteria: 'Name the game; the jury identifies the credited director.',
  },
  {
    id: 'narrative',
    order: 3,
    name: 'Achievement in Narrative',
    description: 'Writing, structure and character work that lingered after the credits.',
  },
  {
    id: 'art-direction',
    order: 4,
    name: 'Distinguished Art Direction',
    description: 'Visual identity, world-building and the discipline behind a coherent look.',
  },
  {
    id: 'score',
    order: 5,
    name: 'Original Score and Sound',
    description: 'Composition, sound design and the craft of making a world audible.',
  },
  {
    id: 'performance',
    order: 6,
    name: 'Best Performance',
    description: 'A single leading or supporting performance in a released title.',
    criteria: 'Name the performer and the role, e.g. "A. Nolan as Vesper".',
  },
  {
    id: 'independent',
    order: 7,
    name: 'Independent Game of the Year',
    description: 'The finest work from a studio operating without a publisher.',
  },
  {
    id: 'ongoing',
    order: 8,
    name: 'Best Ongoing Game',
    description: 'A live title that grew meaningfully over the past twelve months.',
  },
  {
    id: 'debut',
    order: 9,
    name: 'Debut Studio of the Year',
    description: 'A first commercial release that announced a studio worth watching.',
    locked: true,
  },
  {
    id: 'community',
    order: 10,
    name: 'Community Choice',
    description: 'The people\u2019s pick, tallied from the open floor.',
    maxSuggestions: 1,
  },
]

export const mockSuggestions: Suggestion[] = [
  { id: 'sg_1', categoryId: 'goty', text: 'Hollow Fields', updatedAt: '2026-09-02T18:11:00Z' },
  { id: 'sg_2', categoryId: 'goty', text: 'Sable Harbour', updatedAt: '2026-09-02T18:11:00Z' },
  { id: 'sg_3', categoryId: 'narrative', text: 'The Cartographer\u2019s Widow', updatedAt: '2026-09-04T09:40:00Z' },
  { id: 'sg_4', categoryId: 'debut', text: 'Nine Tenths Studio', updatedAt: '2026-08-21T12:02:00Z' },
]

export const mockNominees: Nominee[] = [
  {
    id: 'nominee-1',
    categoryId: 'goty',
    title: 'Hollow Fields',
    description: 'A quiet, expansive journey through a world that remembers every choice.',
    imageUrls: ['https://images.unsplash.com/photo-1470770841072-f978cf4d019e?auto=format&fit=crop&w=1200&q=80'],
    assignedUserIds: [mockUser.id],
  },
  {
    id: 'nominee-2',
    categoryId: 'goty',
    title: 'Sable Harbour',
    description: 'A vivid new vision of exploration, place, and the people who make a home.',
    imageUrls: ['https://images.unsplash.com/photo-1500530855697-b586d89ba3ee?auto=format&fit=crop&w=1200&q=80'],
    assignedUserIds: [mockUser.id],
  },
  {
    id: 'nominee-3',
    categoryId: 'narrative',
    title: 'The Cartographer’s Widow',
    description: 'A character-driven mystery told in maps, memories, and missing places.',
    imageUrls: [],
    assignedUserIds: [mockUser.id],
  },
]

export const mockCases: NominationCase[] = [
  {
    id: 'case-1',
    nomineeId: 'nominee-1',
    text: 'Hollow Fields turns restraint into its greatest strength: every quiet discovery feels earned, and every corner of its world invites curiosity rather than demanding attention.',
    imageUrls: [],
  },
  {
    id: 'case-2',
    nomineeId: 'nominee-2',
    text: 'Sable Harbour builds a place that feels lived in from the first hour. Its distinctive visual language and generous sense of discovery stay with you long after the journey ends.',
    imageUrls: [],
  },
]
