import { useCallback, useEffect, useRef, useState } from "react";
import { useClip, type ClipSource } from "./useVoices";

/** Plays one clip at a time and stops when the page closes. */
export function useClipPlayer(source: ClipSource = "voices") {
	const getClip = useClip(source);
	// One element for all clips: a phone that lets it play once lets it play on.
	const audio = useRef<HTMLAudioElement | null>(null);
	const wanted = useRef<{ id: number } | null>(null);
	const [playing, setPlaying] = useState<number | null>(null);
	const [error, setError] = useState<string | null>(null);

	const stop = useCallback(() => {
		wanted.current = null;
		setPlaying(null);
		const element = audio.current;
		if (element?.src) {
			element.pause();
			URL.revokeObjectURL(element.src);
			element.removeAttribute("src");
		}
	}, []);

	useEffect(() => stop, [stop]);

	const play = useCallback(async (id: number) => {
		stop();
		setError(null);
		const request = { id };
		wanted.current = request;
		setPlaying(id);
		try {
			const url = await getClip(id);
			if (wanted.current !== request) {
				URL.revokeObjectURL(url);
				return;
			}
			const element = (audio.current ??= new Audio());
			element.onended = stop;
			element.src = url;
			await element.play();
		} catch (e) {
			if (wanted.current !== request) return; // stopped by the user
			stop();
			// The browser wants a tap before the first sound: the play button is there for that.
			if (e instanceof DOMException && e.name === "NotAllowedError") return;
			setError(e instanceof Error ? e.message : "This clip cannot be played");
		}
	}, [getClip, stop]);

	const toggle = useCallback((id: number) => {
		if (wanted.current?.id === id) stop();
		else void play(id);
	}, [play, stop]);

	return { playing, error, play, toggle, stop, getClip };
}

export type ClipPlayer = ReturnType<typeof useClipPlayer>;

/** Plays a clip as soon as it is shown, and gets the next one ready. */
export function useAutoplay({ play, stop, getClip }: ClipPlayer, clip: number | undefined, next: number | undefined) {
	useEffect(() => {
		if (clip === undefined) stop();
		else void play(clip);
	}, [clip, play, stop]);
	useEffect(() => {
		// The browser keeps the answer, so that playing it later needs no waiting.
		if (next !== undefined) getClip(next).then(URL.revokeObjectURL, () => undefined);
	}, [next, getClip]);
}
