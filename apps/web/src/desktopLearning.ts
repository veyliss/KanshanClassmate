export const desktopLearningDraftLimit = 8000

export type DesktopLearningRequest = { userID: string } & (
  | { kind: 'draft'; text: string }
  | { kind: 'review'; goalID: string; stepID: string; reviewID: string }
)
