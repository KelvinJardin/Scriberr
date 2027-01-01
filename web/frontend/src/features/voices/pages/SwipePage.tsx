import { useEffect, useRef, useState, type ReactNode } from "react";
import { Link, useParams, useSearchParams } from "react-router-dom";
import { AnimatePresence, motion, useMotionValue, useTransform } from "framer-motion";
import { Check, Loader2, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { CheckLayout, ClipFace } from "@/features/voices/components/CheckLayout";
import { useAutoplay, useClipPlayer } from "@/features/voices/hooks/useClipPlayer";
import { isDoubtful, useSteadyLists, type ListedClip } from "@/features/voices/hooks/useSteadyLists";
import { useClipAnswer, usePerson } from "@/features/voices/hooks/useVoices";
import { clock, count } from "@/features/voices/utils";

type Verdict = "yes" | "no";

const SWIPE = 90; // pixels that count as an answer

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
						<SwipeCard key={current.id} name={name} onSwipe={mark}>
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

/** Answers with the arrow keys on a computer. */
function useArrowKeys(mark: (verdict: Verdict) => void) {
	const latest = useRef(mark);
	useEffect(() => {
		latest.current = mark;
	});
	useEffect(() => {
		const press = (e: KeyboardEvent) => {
			if (e.repeat) return;
			if (e.key === "ArrowRight") latest.current("yes");
			if (e.key === "ArrowLeft") latest.current("no");
		};
		window.addEventListener("keydown", press);
		return () => window.removeEventListener("keydown", press);
	}, []);
}

const card = {
	shown: { x: 0, opacity: 1, scale: 1 },
	next: { x: 0, opacity: 0, scale: 0.95 },
	gone: (verdict?: Verdict) => ({ x: verdict === "no" ? -400 : 400, opacity: 0 }),
};

function SwipeCard({ name, onSwipe, children, ref }: { name: string; onSwipe: (verdict: Verdict) => void; children: ReactNode; ref?: React.Ref<HTMLDivElement> }) {
	const x = useMotionValue(0);
	const rotate = useTransform(x, [-200, 200], [-8, 8]);
	const yes = useTransform(x, [20, SWIPE], [0, 1]);
	const no = useTransform(x, [-SWIPE, -20], [1, 0]);
	const badge = "pointer-events-none absolute top-4 rounded-[var(--radius-btn)] border-2 bg-[var(--bg-card)] px-3 py-1 font-bold";
	return (
		<motion.div
			ref={ref}
			className="relative w-full cursor-grab touch-pan-y select-none active:cursor-grabbing"
			style={{ x, rotate }}
			variants={card}
			initial="next"
			animate="shown"
			exit="gone"
			transition={{ duration: 0.2 }}
			drag="x"
			dragSnapToOrigin
			dragMomentum={false}
			onDragEnd={(_, { offset, velocity }) => {
				const flick = Math.abs(velocity.x) > 500 && Math.abs(offset.x) > 30 && Math.sign(velocity.x) === Math.sign(offset.x);
				if (Math.abs(offset.x) > SWIPE || flick) onSwipe(offset.x > 0 ? "yes" : "no");
			}}
		>
			{children}
			<motion.span style={{ opacity: yes }} className={`${badge} left-4 border-[var(--success)] text-[var(--success)]`} aria-hidden>{name}</motion.span>
			<motion.span style={{ opacity: no }} className={`${badge} right-4 border-[var(--error)] text-[var(--error)]`} aria-hidden>Not {name}</motion.span>
		</motion.div>
	);
}
