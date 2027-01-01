import { useState } from "react";
import type { PersonClip, PersonVoice } from "./useVoices";

/** A clip with the recording it comes from. */
export type ListedClip = PersonClip & { voice: PersonVoice };

/** Scriberr is not sure of this clip, or of the whole recording it is in. */
export function isDoubtful({ check, voice }: ListedClip) {
	return check || (voice.named && !voice.confirmed && voice.match < 90);
}

/** Clips that are most likely wrong come first. Clips that cannot be played come last. */
function leastSureFirst(a: ListedClip, b: ListedClip) {
	return Number(a.voice.deleted) - Number(b.voice.deleted) || Number(b.check) - Number(a.check) || a.fit - b.fit;
}

/**
 * Splits clips into doubtful and sure, and keeps each where it was first shown. Every answer
 * changes how sure Scriberr is of the others, and a list that moves under the thumb leads
 * to wrong answers.
 */
export function useSteadyLists(clips: ListedClip[]) {
	const [known, setKnown] = useState<{ id: number; doubtful: boolean }[]>([]);
	const added = clips
		.filter((c) => !known.some((k) => k.id === c.id))
		.sort(leastSureFirst)
		.map((c) => ({ id: c.id, doubtful: isDoubtful(c) }));
	const all = [...known, ...added];
	if (added.length > 0) setKnown(all);
	const byId = new Map(clips.map((c) => [c.id, c]));
	const pick = (doubtful: boolean) => all.filter((k) => k.doubtful === doubtful).flatMap((k) => byId.get(k.id) ?? []);
	return { doubtful: pick(true), sure: pick(false), startAgain: () => setKnown([]) };
}
