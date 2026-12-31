/** The id of the list of known names that name fields offer. */
export const PEOPLE_LIST = "voice-people";

export function count(n: number, noun: string) {
	return `${n} ${noun}${n === 1 ? "" : "s"}`;
}

/** Finds a person by a name as the user typed it. */
export function findPerson<T extends { name: string }>(people: T[], name: string) {
	const wanted = name.trim().replace(/\s+/g, " ").toLowerCase();
	return people.find((p) => p.name.toLowerCase() === wanted);
}

export function clock(seconds: number) {
	const s = Math.floor(seconds);
	const parts = [Math.floor(s / 60) % 60, s % 60].map((n) => String(n).padStart(2, "0"));
	const hours = Math.floor(s / 3600);
	return hours > 0 ? `${hours}:${parts.join(":")}` : parts.join(":");
}
