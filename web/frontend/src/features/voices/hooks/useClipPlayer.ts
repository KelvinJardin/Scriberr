import { useCallback, useEffect, useRef, useState } from "react";
import { useVoiceClip } from "./useVoices";

/** Plays one clip at a time and stops when the page closes. */
export function useClipPlayer() {
	const getClip = useVoiceClip();
	const audio = useRef<HTMLAudioElement | null>(null);
	const wanted = useRef<number | null>(null);
	const [playing, setPlaying] = useState<number | null>(null);
	const [error, setError] = useState<string | null>(null);

	const stop = useCallback(() => {
		wanted.current = null;
		setPlaying(null);
		if (audio.current) {
			audio.current.pause();
			URL.revokeObjectURL(audio.current.src);
			audio.current = null;
		}
	}, []);

	useEffect(() => stop, [stop]);

	const toggle = async (id: number) => {
		const again = wanted.current === id;
		stop();
		setError(null);
		if (again) return;
		wanted.current = id;
		setPlaying(id);
		try {
			const url = await getClip(id);
			if (wanted.current !== id) {
				URL.revokeObjectURL(url);
				return;
			}
			const element = new Audio(url);
			element.onended = stop;
			audio.current = element;
			await element.play();
		} catch (e) {
			if (wanted.current !== id) return; // stopped by the user
			stop();
			setError(e instanceof Error ? e.message : "This clip cannot be played");
		}
	};

	return { playing, error, toggle, stop };
}

export type ClipPlayer = ReturnType<typeof useClipPlayer>;
