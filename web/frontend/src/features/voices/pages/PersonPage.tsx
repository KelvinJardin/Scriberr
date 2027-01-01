import { useState, type ReactNode } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { ArrowLeft, Check, ChevronDown, Loader2, Pencil, Play, Search, Trash2, UserRound, X } from "lucide-react";
import { Header } from "@/components/Header";
import { MainLayout } from "@/components/layout/MainLayout";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { PlayButton } from "@/features/voices/components/PlayButton";
import { useClipPlayer, type ClipPlayer } from "@/features/voices/hooks/useClipPlayer";
import {
	useClipAnswer,
	usePerson,
	useVoiceChange,
	useVoices,
	type PersonClip,
	type PersonVoice,
} from "@/features/voices/hooks/useVoices";
import { useSteadyLists, type ListedClip } from "@/features/voices/hooks/useSteadyLists";
import { clock, count, findPerson, PEOPLE_LIST } from "@/features/voices/utils";

/** What the undo bar takes back. */
type LastAnswer =
	| { kind: "clip"; clip: number; verdict: "yes" | "no"; before: PersonClip["verdict"]; named: boolean }
	| { kind: "recording"; voice: number; title: string };

export function PersonPage() {
	const id = Number(useParams().personId);
	return <Person key={id} id={id} />;
}

function Person({ id }: { id: number }) {
	const navigate = useNavigate();
	const { data: person, isLoading, error: loadError } = usePerson(id);
	const { data: voices } = useVoices();
	const change = useVoiceChange();
	const answer = useClipAnswer(id);
	const player = useClipPlayer();
	const [mode, setMode] = useState<"view" | "rename" | "forget">("view");
	const [name, setName] = useState("");
	const [moved, setMoved] = useState("");
	const [last, setLast] = useState<LastAnswer | null>(null);

	const busy = change.isPending;
	const error = change.error?.message ?? answer.error?.message ?? player.error ?? loadError?.message;
	const voicesHere = person?.voices ?? [];
	const clips = voicesHere.flatMap((voice) => voice.clips.map((clip) => ({ ...clip, voice })));
	const { doubtful, sure, startAgain } = useSteadyLists(clips.filter((c) => c.verdict !== "yes"));
	const confirmed = clips.filter((c) => c.verdict === "yes");
	const removed = voicesHere.flatMap((voice) => voice.removed.map((clip) => ({ ...clip, voice })));
	const doubts = voicesHere.filter((v) => v.sounds_like);
	const recordings = voicesHere.filter((v) => v.named);
	const isNamed = (clip: number) => voicesHere.find((v) => [...v.clips, ...v.removed].some((c) => c.id === clip))?.named ?? false;

	const failed = { onError: () => setLast(null) }; // nothing was saved after all
	const mark = (clip: PersonClip, verdict: "yes" | "no") => {
		player.stop();
		change.reset();
		setMoved("");
		answer.mutate({ clip: clip.id, verdict, person_id: id }, failed);
		setLast({ kind: "clip", clip: clip.id, verdict, before: clip.verdict, named: isNamed(clip.id) });
	};
	const give = (clip: number, to: string) => {
		answer.mutate({ clip, verdict: "yes", name: to, person_id: findPerson(voices?.people ?? [], to)?.id }, {
			onSuccess: () => setMoved(`Clip moved to ${to.trim()}.`),
		});
		setLast(null);
	};
	const undo = (answered: LastAnswer) => {
		if (answered.kind === "recording") {
			change.mutate({ method: "POST", path: "undo", body: { id: answered.voice } }, { onSuccess: () => setLast(null) });
			return;
		}
		const { clip, before, named } = answered;
		// After a No that took the name off the recording, only a Yes brings the clip back.
		answer.mutate({ clip, verdict: named && !isNamed(clip) ? "yes" : before, person_id: id });
		setLast(null);
	};
	const nameVoice = (voice: PersonVoice, to: string) => change.mutate({ method: "POST", path: "name", body: { id: voice.id, name: to } });
	const reject = (voice: PersonVoice) => {
		setLast(null);
		change.mutate({ method: "POST", path: "reject", body: { ids: [voice.id], person_id: id } }, {
			onSuccess: () => setLast({ kind: "recording", voice: voice.id, title: voice.title }),
		});
	};
	const find = () => {
		player.stop();
		answer.reset();
		setLast(null);
		setMoved("");
		change.mutate({ method: "POST", path: `people/${id}/find` }, {
			onSuccess: ({ found = 0 }) => {
				startAgain();
				setMoved(found > 0
					? `Found ${person?.name} in ${count(found, "more voice")}. The clips are in the list below.`
					: `No more voices sound like ${person?.name}.`);
			},
		});
	};
	const list = (items: ListedClip[]) => (
		<ul className="divide-y divide-[var(--border-subtle)]">
			{items.map((clip) => <Clip key={clip.id} clip={clip} name={person?.name ?? ""} player={player} onMark={mark} />)}
		</ul>
	);
	const rename = (to: string) => {
		answer.reset();
		change.mutate({ method: "PUT", path: `people/${id}`, body: { name: to } }, {
			onSuccess: ({ people }) => {
				setMode("view");
				// The name of someone else merges the two people.
				const target = findPerson(people, to);
				if (target && target.id !== id) navigate(`/voices/${target.id}`, { replace: true });
			},
		});
	};

	return (
		<MainLayout header={<Header />}>
			<Button size="lg" variant="ghost" asChild className="-ml-3 mb-2">
				<Link to="/voices"><ArrowLeft className="h-4 w-4" /> Voices</Link>
			</Button>
			{isLoading && <Loader2 className="mx-auto h-6 w-6 animate-spin" />}
			{person === null && <p className="text-[var(--text-secondary)]">This person does not exist any more.</p>}

			{person && (
				<>
					<datalist id={PEOPLE_LIST}>
						{voices?.people.filter((p) => p.id !== id).map((p) => <option key={p.id} value={p.name} />)}
					</datalist>

					{mode === "rename" ? (
						<form
							className="flex items-center gap-2"
							onSubmit={(e) => {
								e.preventDefault();
								rename(name);
							}}
						>
							<Input className="h-10 min-w-0 flex-1" autoFocus value={name} maxLength={100} onChange={(e) => setName(e.target.value)} aria-label={`New name for ${person.name}`} />
							<Button type="button" size="lg" variant="ghost" onClick={() => setMode("view")}>Cancel</Button>
							<Button type="submit" size="lg" variant={name.trim() ? "brand" : "outline"} disabled={busy || !name.trim()}>Save</Button>
						</form>
					) : (
						<div className="flex items-center gap-1">
							<h1 className="min-w-0 flex-1 truncate font-display text-2xl font-bold text-[var(--text-primary)]">{person.name}</h1>
							<Button
								variant="ghost"
								size="icon"
								className="h-11 w-11"
								aria-label={`Rename ${person.name}`}
								onClick={() => {
									setName(person.name);
									setMode("rename");
								}}
							>
								<Pencil className="h-4 w-4" />
							</Button>
							<Button variant="ghost" size="icon" className="h-11 w-11" aria-label={`Forget ${person.name}`} onClick={() => setMode("forget")}>
								<Trash2 className="h-4 w-4" />
							</Button>
						</div>
					)}
					{mode === "forget" && (
						<div className="mt-2 flex flex-wrap items-center gap-2 rounded-[var(--radius-card)] border border-[var(--error)] p-3">
							<p className="min-w-48 flex-1 text-sm">Forget how {person.name} sounds? Names in recordings stay.</p>
							<Button size="lg" variant="ghost" onClick={() => setMode("view")}>Cancel</Button>
							<Button
								size="lg"
								variant="outline"
								className="border-[var(--error)] text-[var(--error)]"
								disabled={busy}
								onClick={() => change.mutate({ method: "DELETE", path: `people/${id}` }, { onSuccess: () => navigate("/voices", { replace: true }) })}
							>
								Forget
							</Button>
						</div>
					)}

					<p className="mt-1 text-[var(--text-secondary)]">
						Tick the clips that are {person.name}. Cross the ones that are not.
					</p>
					<Button size="lg" variant="outline" className="mt-3" disabled={busy} onClick={find}>
						<Search className="h-4 w-4" /> Find more of {person.name}
					</Button>
					<Button
						size="lg"
						variant={person.me ? "brand" : "outline"}
						className="ml-2 mt-3"
						disabled={busy}
						aria-pressed={person.me}
						onClick={() => change.mutate({ method: "PUT", path: `people/${id}/me`, body: { me: !person.me } })}
					>
						<UserRound className="h-4 w-4" /> This is me
					</Button>
					<div className="sticky top-0 z-30 bg-[var(--bg-main)] text-sm" aria-live="polite">
						{error
							? <p className="py-2 text-[var(--error)]">{error}</p>
							: moved && <p className="py-2 font-medium text-[var(--text-primary)]">{moved}</p>}
					</div>

					<div className="mt-4 space-y-6 pb-32">
						{doubts.map((voice) => (
							<WrongName
								key={voice.id}
								voice={voice}
								name={person.name}
								busy={busy}
								onKeep={() => nameVoice(voice, person.name)}
								onChange={() => nameVoice(voice, voice.sounds_like!.name)}
							/>
						))}

						<section className={cardClass}>
							<h2 className="font-semibold text-[var(--text-primary)]">
								{doubtful.length > 0 ? `Please check (${doubtful.length})` : "Nothing to check"}
							</h2>
							{doubtful.length > 0 && <p className="text-xs text-[var(--text-secondary)]">Scriberr is not sure of these. The least certain come first.</p>}
							{doubtful.length > 0 && <PlayAll to={`/voices/${id}/check`} />}
							{list(doubtful)}
						</section>
						{sure.length > 0 && (
							<section className={cardClass}>
								<h2 className="font-semibold text-[var(--text-primary)]">Probably {person.name} ({sure.length})</h2>
								<p className="text-xs text-[var(--text-secondary)]">
									Already counted as {person.name}. You do not have to tick these, but you can.
								</p>
								<PlayAll to={`/voices/${id}/check?sure`} />
								{list(sure)}
							</section>
						)}

						{confirmed.length > 0 && <Fold title={count(confirmed.length, "confirmed clip")}>{list(confirmed)}</Fold>}
						{removed.length > 0 && <Fold title={count(removed.length, "removed clip")}>{list(removed)}</Fold>}
						{recordings.length > 0 && (
							<Fold title={count(recordings.length, "recording")}>
								<ul className="divide-y divide-[var(--border-subtle)]">
									{recordings.map((voice) => (
										<Recording
											key={voice.id}
											voice={voice}
											name={person.name}
											twice={voicesHere.some((v) => v.id !== voice.id && v.job_id === voice.job_id)}
											busy={busy}
											onConfirm={() => nameVoice(voice, person.name)}
											onReject={() => reject(voice)}
										/>
									))}
								</ul>
							</Fold>
						)}
					</div>

					{last && (
						<AnswerBar
							key={last.kind === "clip" ? `clip-${last.clip}` : `recording-${last.voice}`}
							text={last.kind === "recording"
								? `Not ${person.name}: ${last.title}`
								: last.verdict === "yes" ? "Clip confirmed." : `Clip removed from ${person.name}.`}
							busy={busy}
							onGive={last.kind === "clip" && last.verdict === "no" ? (to) => give(last.clip, to) : undefined}
							onUndo={() => undo(last)}
							onClose={() => setLast(null)}
						/>
					)}
				</>
			)}
		</MainLayout>
	);
}

const cardClass = "rounded-[var(--radius-card)] border border-[var(--border-subtle)] bg-[var(--bg-card)] p-3 sm:p-4";

function day(date: string | null) {
	return date && new Date(date).toLocaleDateString(undefined, { dateStyle: "medium" });
}

function RecordingTitle({ voice }: { voice: PersonVoice }) {
	if (voice.deleted) return voice.title;
	return <Link to={`/audio/${voice.job_id}`} className="underline-offset-4 hover:underline">{voice.title}</Link>;
}

function PlayAll({ to }: { to: string }) {
	return (
		<Button size="lg" variant="brand" className="my-3 w-full" asChild>
			<Link to={to}><Play className="h-4 w-4" /> Play all and swipe</Link>
		</Button>
	);
}

/** A part of the page that is closed until it is needed. */
function Fold({ title, children }: { title: string; children: ReactNode }) {
	const [open, setOpen] = useState(false);
	return (
		<section className={cardClass}>
			<Button size="lg" variant="ghost" className="w-full justify-between" aria-expanded={open} onClick={() => setOpen(!open)}>
				{title}
				<ChevronDown className={open ? "h-4 w-4 rotate-180" : "h-4 w-4"} />
			</Button>
			{open && children}
		</section>
	);
}

interface WrongNameProps {
	voice: PersonVoice;
	name: string;
	busy: boolean;
	onKeep: () => void;
	onChange: () => void;
}

/** A whole recording that sounds like someone else. */
function WrongName({ voice, name, busy, onKeep, onChange }: WrongNameProps) {
	const like = voice.sounds_like!;
	return (
		<section className={`${cardClass} bg-[var(--warning-translucent)]`}>
			<p className="text-sm text-[var(--text-primary)]">
				In <RecordingTitle voice={voice} />{voice.date && ` (${day(voice.date)})`}, {name} sounds like <strong>{like.name}</strong> ({like.percent}% match).
			</p>
			<div className="mt-2 flex flex-wrap gap-2">
				<Button size="lg" variant="outline" disabled={busy} onClick={onKeep}>Keep {name}</Button>
				<Button size="lg" variant="brand" disabled={busy} onClick={onChange}>Change to {like.name}</Button>
			</div>
		</section>
	);
}

interface RecordingProps {
	voice: PersonVoice;
	name: string;
	twice: boolean; // the recording has this person under two labels
	busy: boolean;
	onConfirm: () => void;
	onReject: () => void;
}

/** Answers for a whole recording at once. */
function Recording({ voice, name, twice, busy, onConfirm, onReject }: RecordingProps) {
	const facts = [
		day(voice.date),
		twice && voice.speaker.replace("_", " ").toLowerCase(),
		voice.confirmed ? "Named by you" : "Named automatically",
		voice.match > 0 && `${voice.match}% like the other recordings`,
	].filter(Boolean);

	return (
		<li className="py-3">
			<p className="truncate font-medium text-[var(--text-primary)]"><RecordingTitle voice={voice} /></p>
			<p className="text-xs text-[var(--text-secondary)]">{facts.join(" · ")}</p>
			<div className="mt-2 flex flex-wrap gap-2">
				{!voice.confirmed && (
					<Button size="lg" variant="outline" disabled={busy} onClick={onConfirm}><Check className="h-4 w-4" /> This is {name}</Button>
				)}
				<Button size="lg" variant="outline" disabled={busy} onClick={onReject}><X className="h-4 w-4" /> Not {name}</Button>
			</div>
		</li>
	);
}

interface ClipProps {
	clip: ListedClip;
	name: string;
	player: ClipPlayer;
	onMark: (clip: PersonClip, verdict: "yes" | "no") => void;
}

function Clip({ clip, name, player, onMark }: ClipProps) {
	const hint = clip.found_in ? `Now in ${clip.found_in}` : clip.check && (clip.sounds_like ? `Sounds like ${clip.sounds_like}` : "May be someone else");
	return (
		<li className="flex items-center gap-2 py-2 sm:gap-3">
			<PlayButton clip={clip.id} player={player} label={`Play clip at ${clock(clip.start)}`} disabled={clip.voice.deleted} />
			<div className="min-w-0 flex-1">
				{hint && <p className="text-xs font-medium text-[var(--text-primary)]">{hint}</p>}
				<p className="line-clamp-2 text-sm text-[var(--text-primary)]">{clip.quote ? `“${clip.quote}”` : "No words"}</p>
				<p className="line-clamp-2 text-xs text-[var(--text-secondary)]">
					{clock(clip.start)} · <RecordingTitle voice={clip.voice} />{clip.voice.date && ` · ${day(clip.voice.date)}`}
				</p>
			</div>
			<div className="flex shrink-0 gap-1">
				{clip.verdict !== "yes" && (
					<Button variant="outline" size="icon" className="h-11 w-11" aria-label={`Yes, this is ${name}`} onClick={() => onMark(clip, "yes")}>
						<Check className="h-4 w-4" />
					</Button>
				)}
				{clip.verdict !== "no" && (
					<Button variant="outline" size="icon" className="h-11 w-11" aria-label={`No, this is not ${name}`} onClick={() => onMark(clip, "no")}>
						<X className="h-4 w-4" />
					</Button>
				)}
			</div>
		</li>
	);
}

interface AnswerBarProps {
	text: string;
	busy: boolean;
	onGive?: (name: string) => void; // absent after a Yes
	onUndo: () => void;
	onClose: () => void;
}

/** After an answer: take it back or, after a No, say who it is instead. */
function AnswerBar({ text, busy, onGive, onUndo, onClose }: AnswerBarProps) {
	const [name, setName] = useState("");
	return (
		<div className="fixed inset-x-0 bottom-0 z-40 border-t border-[var(--border-subtle)] bg-[var(--bg-card)] p-3 shadow-[var(--shadow-float)]">
			<div className="mx-auto w-full max-w-[912px]">
				<div className="flex items-center gap-2">
					<p role="status" className="min-w-0 flex-1 truncate text-sm font-medium text-[var(--text-primary)]">{text}</p>
					<Button size="lg" variant="outline" disabled={busy} onClick={onUndo}>Undo</Button>
					<Button variant="ghost" size="icon" className="h-10 w-10" aria-label="Close" onClick={onClose}><X className="h-4 w-4" /></Button>
				</div>
				{onGive && (
					<form
						className="mt-2 flex items-center gap-2"
						onSubmit={(e) => {
							e.preventDefault();
							onGive(name);
						}}
					>
						<Input className="h-10 min-w-0 flex-1" value={name} list={PEOPLE_LIST} maxLength={100} onChange={(e) => setName(e.target.value)} placeholder="Who is it? (optional)" aria-label="Who is it?" />
						<Button type="submit" size="lg" variant={name.trim() ? "brand" : "outline"} disabled={!name.trim()}>Save</Button>
					</form>
				)}
			</div>
		</div>
	);
}
