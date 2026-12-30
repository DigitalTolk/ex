// Draft generations a send has condemned: the server clears a sent draft
// asynchronously, so a read racing that clear can briefly return it. Every
// read of the drafts filters these (draftsQuery); useDrafts writes them.
export const condemnedDraftGens = new Set<string>();
