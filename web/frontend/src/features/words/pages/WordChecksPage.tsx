import { useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { AnimatePresence } from "framer-motion";
import { Check, Loader2, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { CheckLayout, ClipFace } from "@/features/voices/components/CheckLayout";
import { SwipeCard } from "@/features/voices/components/SwipeCard";
import { useArrowKeys, type Verdict } from "@/features/voices/hooks/useArrowKeys";
import { useAutoplay, useClipPlayer } from "@/features/voices/hooks/useClipPlayer";
import { count } from "@/features/voices/utils";
import { useWordChange, useWordChecks, useWords, type WordCheck } from "@/features/words/hooks/useWords";

const WORDS_LIST = "dictionary-words";

/** Is this word right? One question at a time: swipe, choose another word, or type it. */
export function WordChecksPage() {
	const recording = useSearchParams()[0].get("recording") ?? "";
	const back = recording ? `/audio/${recording}` : "/words";
	const { data: checks, isLoading, error: loadError } = useWordChecks(recording);
	const { data: words } = useWords();
	const change = useWordChange();
	const player = useClipPlayer("words");
	const [done, setDone] = useState<number[]>([]);
	const [shown, setShown] = useState<WordCheck | null>(null);
	const [last, setLast] = useState<{ check: WordCheck; way: Verdict } | null>(null);

	// An answer can settle other words, so the list changes. The word on screen stays.
	const open = (checks ?? []).filter((c) => !done.includes(c.id));
	const current = shown && !done.includes(shown.id) ? shown : open.at(0) ?? null;
	if (current !== shown) setShown(current);
	const next = open.find((c) => c.id !== current?.id);
	useAutoplay(player, current?.id, next?.id);

	const reopen = (check: WordCheck) => {
		setDone((old) => old.filter((id) => id !== check.id));
		setShown(check);
		setLast(null);
	};
	const answer = (status: "right" | "ignored" | "fixed", text = "") => {
		if (!current) return;
		player.stop();
		change.mutate({ method: "PUT", path: `/checks/${current.id}`, body: { status, text } }, { onError: () => reopen(current) });
		setDone((old) => [...old, current.id]);
		setLast({ check: current, way: status === "ignored" ? "no" : "yes" });
	};
	const swipe = (verdict: Verdict) => answer(verdict === "yes" ? "right" : "ignored");
	const undo = last && (() => {
		change.mutate({ method: "POST", path: `/checks/${last.check.id}/undo` });
		reopen(last.check);
	});
	useArrowKeys(swipe);

	const terms = words?.terms.filter((t) => !t.ignored).map((t) => t.text) ?? [];
	return (
		<CheckLayout
			back={back}
			title="Is this word right?"
			left={open.length}
			error={change.error?.message ?? player.error ?? loadError?.message}
			onUndo={undo ?? undefined}
		>
			<datalist id={WORDS_LIST}>
				{[...new Set([...terms, ...(words?.people ?? [])])].map((w) => <option key={w} value={w} />)}
			</datalist>
			{isLoading && <Loader2 className="mx-auto h-6 w-6 animate-spin" />}
			{current && (
				<>
					<AnimatePresence mode="popLayout" initial={false} custom={last?.way}>
						<SwipeCard key={current.id} yes="It is right" no="Ignore" onSwipe={swipe}>
							<ClipFace
								clip={current.id}
								quote={<>{current.before} <mark className="rounded bg-[var(--warning-translucent)] px-1 font-bold text-[var(--text-primary)]">{current.heard}</mark> {current.after}</>}
								title={`${current.title} · ${new Date(current.date).toLocaleDateString(undefined, { dateStyle: "medium" })}`}
								about={current.count > 1 ? `Heard ${current.count} times in ${count(current.recordings, "recording")}. One answer counts for all.` : ""}
								player={player}
							/>
						</SwipeCard>
					</AnimatePresence>
					<div className="mt-5 grid grid-cols-2 gap-3">
						<Button variant="outline" className="h-14 text-base" onClick={() => swipe("no")}><X className="size-5" /> Ignore</Button>
						<Button variant="outline" className="h-14 text-base" onClick={() => swipe("yes")}><Check className="size-6 text-[var(--success)]" /> It is right</Button>
					</div>
					<p className="mb-2 mt-5 text-sm font-medium text-[var(--text-primary)]">It must be</p>
					{current.options.length > 0 && (
						<div className="mb-3 flex flex-wrap gap-3">
							{current.options.map((option) => (
								<Button key={option} variant="outline" className="h-14 min-w-[calc(50%-0.375rem)] max-w-full flex-1 text-base" onClick={() => answer("fixed", option)}>
									<span className="truncate">{option}</span>
								</Button>
							))}
						</div>
					)}
					<OwnWord key={`own-${current.id}`} onSave={(text) => answer("fixed", text)} />
				</>
			)}
			{checks && !current && (
				<div className="space-y-3 py-10 text-center">
					<p className="text-lg font-semibold text-[var(--text-primary)]">All checked</p>
					<Button size="lg" variant="brand" asChild><Link to={back}>Done</Link></Button>
				</div>
			)}
		</CheckLayout>
	);
}

function OwnWord({ onSave }: { onSave: (text: string) => void }) {
	const [text, setText] = useState("");
	return (
		<form
			className="flex items-center gap-2"
			onSubmit={(e) => {
				e.preventDefault();
				onSave(text);
			}}
		>
			<Input className="h-12 min-w-0 flex-1" list={WORDS_LIST} autoComplete="off" value={text} maxLength={100} onChange={(e) => setText(e.target.value)} placeholder="Type the right word" aria-label="The right word" />
			<Button type="submit" className="h-12" variant="brand" disabled={!text.trim()}>Save</Button>
		</form>
	);
}
