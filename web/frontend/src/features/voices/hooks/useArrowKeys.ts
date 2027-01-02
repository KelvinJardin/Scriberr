import { useEffect, useRef } from "react";

export type Verdict = "yes" | "no";

/** Answers with the arrow keys on a computer. */
export function useArrowKeys(mark: (verdict: Verdict) => void) {
	const latest = useRef(mark);
	useEffect(() => {
		latest.current = mark;
	});
	useEffect(() => {
		const press = (e: KeyboardEvent) => {
			if (e.repeat || e.target instanceof HTMLInputElement) return;
			if (e.key === "ArrowRight") latest.current("yes");
			if (e.key === "ArrowLeft") latest.current("no");
		};
		window.addEventListener("keydown", press);
		return () => window.removeEventListener("keydown", press);
	}, []);
}
