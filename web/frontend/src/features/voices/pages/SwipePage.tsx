import { useState } from "react";
import { Link, useParams, useSearchParams } from "react-router-dom";
import { AnimatePresence } from "framer-motion";
import { Check, Loader2, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { CheckLayout, ClipFace } from "@/features/voices/components/CheckLayout";
import { SwipeCard } from "@/features/voices/components/SwipeCard";
import { useArrowKeys, type Verdict } from "@/features/voices/hooks/useArrowKeys";
import { useAutoplay, useClipPlayer } from "@/features/voices/hooks/useClipPlayer";
import { isDoubtful, useSteadyLists, type ListedClip } from "@/features/voices/hooks/useSteadyLists";
import { useClipAnswer, usePerson } from "@/features/voices/hooks/useVoices";
import { clock, count } from "@/features/voices/utils";

export function SwipePage() {
	const id = Number(useParams().personId);
	return <Swipe key={id} id={id} />;
}

/** Yes or no for the clips of one person: each clip plays by itself. */
function Swipe({ id }: { id: number }) {
	const [params, setParams] = useSearchParams();
	const { data: person, isLoading, error: loadError } = usePerson(id);
	const answer = useClipAnswer(id);
	const player = useClipPlayer();
	const [last, setLast] = useState<{ clip: ListedClip; verdict: Verdict } | null>(null);

	const [shown, setShown] = useState(0);
	const [undone, setUndone] = useState<number[]>([]);

	const recording = params.get("recording"); // only the clips of this recording
	const back = recording ? `/audio/${recording}` : `/voices/${id}`;
	const voicesHere = (person?.voices ?? []).filter((voice) => !recording || voice.job_id === recording);
	const clips = voicesHere.flatMap((voice) => voice.clips.map((clip) => ({ ...clip, voice })));
	const { doubtful, sure } = useSteadyLists(clips.filter((c) => c.verdict !== "yes" && !c.voice.deleted));
	const all = [...doubtful, ...sure];
	// Answers make Scriberr sure of other clips: those need no question any more. The clip on
	// screen and the ones that came back with undo stay.
	const queue = params.has("sure") ? all : doubtful.filter((c) => c.id === shown || undone.includes(c.id) || isDoubtful(c));
	const rest = all.length - queue.length;
	const current = queue.at(0);
	if (current && current.id !== shown) setShown(current.id);
	useAutoplay(player, current?.id, queue.at(1)?.id);

	const mark = (verdict: Verdict) => {
		if (!current) return;
		player.stop();
		answer.mutate({ clip: current.id, verdict, person_id: id }, { onError: () => setLast(null) });
		setLast({ clip: current, verdict });
	};
	const undo = last && (() => {
		const voice = person?.voices.find((v) => v.id === last.clip.voice.id);
		// A No on the last clip takes the name off the recording: only a Yes brings the clip back.
		const lostName = last.clip.voice.named && !voice?.named;
		answer.mutate({ clip: last.clip.id, verdict: lostName ? "yes" : "", person_id: id });
		setUndone([...undone, last.clip.id]);
		setLast(null);
	});
	useArrowKeys(mark);

	const name = person?.name ?? "";
	const hint = current && (current.found_in ? `Now in ${current.found_in}` : current.check && current.sounds_like ? `Sounds like ${current.sounds_like}` : "");
	return (
		<CheckLayout
			back={back}
			title={person ? `Is this ${name}?` : "Voices"}
			left={queue.length}
			error={answer.error?.message ?? player.error ?? loadError?.message}
			onUndo={undo ?? undefined}
		>
			{isLoading && <Loader2 className="mx-auto h-6 w-6 animate-spin" />}
			{person === null && <p className="text-[var(--text-secondary)]">This person does not exist any more.</p>}
			{current && (
				<>
					<AnimatePresence mode="popLayout" initial={false} custom={last?.verdict}>
						<SwipeCard key={current.id} yes={name} no={`Not ${name}`} onSwipe={mark}>
							<ClipFace
								clip={current.id}
								quote={current.quote}
								title={`${current.voice.title} · ${clock(current.start)}`}
								about={hint || ""}
								player={player}
							/>
						</SwipeCard>
					</AnimatePresence>
					<div className="mt-5 grid grid-cols-2 gap-3">
						<Button variant="outline" className="h-16 text-base" onClick={() => mark("no")}><X className="size-6 text-[var(--error)]" /> No</Button>
						<Button variant="outline" className="h-16 text-base" onClick={() => mark("yes")}><Check className="size-6 text-[var(--success)]" /> Yes</Button>
					</div>
					<p className="mt-3 text-center text-xs text-[var(--text-secondary)]">Swipe right for yes, left for no</p>
				</>
			)}
			{person && !current && (
				<div className="space-y-3 py-10 text-center">
					<p className="text-lg font-semibold text-[var(--text-primary)]">All checked</p>
					{rest > 0 && (
						<>
							<p className="text-sm text-[var(--text-secondary)]">
								{count(rest, "more clip")} already {rest === 1 ? "counts" : "count"} as {name}. Checking them is optional.
							</p>
							<Button size="lg" variant="outline" onClick={() => setParams({ ...(recording && { recording }), sure: "" }, { replace: true })}>Check them too</Button>
						</>
					)}
					<p><Button size="lg" variant="brand" asChild><Link to={back}>Done</Link></Button></p>
				</div>
			)}
		</CheckLayout>
	);
}
