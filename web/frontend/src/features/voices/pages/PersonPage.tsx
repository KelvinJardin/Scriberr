import { useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { ArrowLeft, Check, Loader2, Pencil, Trash2, X } from "lucide-react";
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
import { clock, count, findPerson, PEOPLE_LIST } from "@/features/voices/utils";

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
	const [onlyChecks, setOnlyChecks] = useState(false);
	const [moved, setMoved] = useState("");
	const [last, setLast] = useState<{ clip: number; text: string } | null>(null);

	const busy = change.isPending;
	const error = change.error?.message ?? answer.error?.message ?? player.error ?? loadError?.message;
	const toCheck = person?.voices.flatMap((v) => v.clips).filter((c) => c.check).length ?? 0;
	const recordings = new Set(person?.voices.filter((v) => v.clips.length > 0).map((v) => v.job_id)).size;
	const total = person?.voices.reduce((sum, v) => sum + v.clips.length, 0) ?? 0;
	const filtered = onlyChecks && toCheck > 0;

	const failed = { onError: () => setLast(null) }; // nothing was removed after all
	const mark = (clip: PersonClip, verdict: "yes" | "no") => {
		player.stop();
		change.reset();
		setMoved("");
		answer.mutate({ clip: clip.id, verdict, person_id: id }, failed);
		setLast(verdict === "no" ? { clip: clip.id, text: `Clip removed from ${person?.name}.` } : null);
	};
	const give = (clip: number, to: string) => {
		answer.mutate({ clip, verdict: "yes", name: to, person_id: findPerson(voices?.people ?? [], to)?.id }, {
			onSuccess: () => setMoved(`Clip moved to ${to.trim()}.`),
		});
		setLast(null);
	};
	const undo = (clip: number) => {
		const named = person?.voices.find((v) => v.removed.some((c) => c.id === clip))?.named;
		// Without the name on the recording, only a Yes brings the clip back.
		answer.mutate({ clip, verdict: named ? "" : "yes", person_id: id });
		setLast(null);
	};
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
						{count(total, "clip")} in {count(recordings, "recording")}. Say Yes or No to teach Scriberr this voice.
					</p>
					<div className="mt-4 flex gap-2" role="group" aria-label="Show clips">
						<Button size="lg" variant={filtered ? "outline" : "secondary"} aria-pressed={!filtered} onClick={() => setOnlyChecks(false)}>All clips</Button>
						<Button size="lg" variant={filtered ? "secondary" : "outline"} aria-pressed={filtered} disabled={toCheck === 0} onClick={() => setOnlyChecks(true)}>
							To check ({toCheck})
						</Button>
					</div>
					<div className="sticky top-0 z-30 bg-[var(--bg-main)] text-sm" aria-live="polite">
						{error
							? <p className="py-2 text-[var(--error)]">{error}</p>
							: moved && <p className="py-2 font-medium text-[var(--text-primary)]">{moved}</p>}
					</div>

					<div className="mt-6 space-y-6 pb-32">
						{person.voices
							.filter((voice) => !filtered || voice.clips.some((c) => c.check))
							.sort((a, b) => Number(b.clips.length > 0) - Number(a.clips.length > 0))
							.map((voice) => (
								<Recording
									key={voice.id}
									voice={voice}
									name={person.name}
									twice={person.voices.some((v) => v.id !== voice.id && v.job_id === voice.job_id)}
									onlyChecks={filtered}
									busy={busy}
									player={player}
									onMark={mark}
									onConfirm={() => change.mutate({ method: "POST", path: "name", body: { id: voice.id, name: person.name } })}
									onChangeTo={(to) => change.mutate({ method: "POST", path: "name", body: { id: voice.id, name: to } })}
									onReject={() => change.mutate({ method: "POST", path: "reject", body: { ids: [voice.id], person_id: id } })}
								/>
							))}
						{person.voices.length === 0 && <p className="text-[var(--text-secondary)]">No clips.</p>}
					</div>

					{last && (
						<RemovedBar
							key={last.clip}
							text={last.text}
							onGive={(to) => give(last.clip, to)}
							onUndo={() => undo(last.clip)}
							onClose={() => setLast(null)}
						/>
					)}
				</>
			)}
		</MainLayout>
	);
}

interface RecordingProps {
	voice: PersonVoice;
	name: string;
	twice: boolean; // the recording has this person under two labels
	onlyChecks: boolean;
	busy: boolean;
	player: ClipPlayer;
	onMark: (clip: PersonClip, verdict: "yes" | "no") => void;
	onConfirm: () => void;
	onChangeTo: (name: string) => void;
	onReject: () => void;
}

function Recording({ voice, name, twice, onlyChecks, busy, player, onMark, onConfirm, onChangeTo, onReject }: RecordingProps) {
	const [showRemoved, setShowRemoved] = useState(false);
	const clips = onlyChecks ? voice.clips.filter((c) => c.check) : voice.clips;
	const facts = [
		voice.date && new Date(voice.date).toLocaleDateString(undefined, { dateStyle: "medium" }),
		twice && voice.speaker.replace("_", " ").toLowerCase(),
		!voice.named ? (clips.length > 0 ? "Only these clips" : "All clips removed") : voice.confirmed ? "Named by you" : "Named automatically",
		voice.match > 0 && `${voice.match}% like the other recordings`,
	].filter(Boolean);

	return (
		<section className="rounded-[var(--radius-card)] border border-[var(--border-subtle)] bg-[var(--bg-card)] p-3 sm:p-4">
			<h2 className="truncate font-semibold text-[var(--text-primary)]">
				{voice.deleted ? voice.title : <Link to={`/audio/${voice.job_id}`} className="underline-offset-4 hover:underline">{voice.title}</Link>}
			</h2>
			<p className="text-xs text-[var(--text-secondary)]">{facts.join(" · ")}</p>

			{voice.sounds_like && (
				<div className="mt-3 rounded-[var(--radius-btn)] bg-[var(--warning-translucent)] p-3">
					<p className="text-sm text-[var(--text-primary)]">
						This sounds like <strong>{voice.sounds_like.name}</strong> ({voice.sounds_like.percent}% match).
					</p>
					<div className="mt-2 flex flex-wrap gap-2">
						<Button size="lg" variant="outline" disabled={busy} onClick={onConfirm}>Keep {name}</Button>
						<Button size="lg" variant="brand" disabled={busy} onClick={() => onChangeTo(voice.sounds_like!.name)}>Change to {voice.sounds_like.name}</Button>
					</div>
				</div>
			)}
			{voice.named && !voice.sounds_like && !onlyChecks && (
				<div className="mt-3 flex flex-wrap gap-2">
					{!voice.confirmed && (
						<Button size="lg" variant="outline" disabled={busy} onClick={onConfirm}><Check className="h-4 w-4" /> All {name}</Button>
					)}
					<Button size="lg" variant="outline" disabled={busy} onClick={onReject}><X className="h-4 w-4" /> Not {name}</Button>
				</div>
			)}

			<ul className="mt-2 divide-y divide-[var(--border-subtle)]">
				{clips.map((clip) => (
					<Clip key={clip.id} clip={clip} name={name} playable={!voice.deleted} player={player} onMark={onMark} />
				))}
			</ul>

			{voice.removed.length > 0 && !onlyChecks && (
				<>
					<Button size="lg" variant="ghost" className="mt-2" aria-expanded={showRemoved} onClick={() => setShowRemoved(!showRemoved)}>
						{showRemoved ? "Hide" : "Show"} {count(voice.removed.length, "removed clip")}
					</Button>
					{showRemoved && (
						<ul className="divide-y divide-[var(--border-subtle)]">
							{voice.removed.map((clip) => (
								<Clip key={clip.id} clip={clip} name={name} playable={!voice.deleted} player={player} onMark={onMark} />
							))}
						</ul>
					)}
				</>
			)}
		</section>
	);
}

interface ClipProps {
	clip: PersonClip;
	name: string;
	playable: boolean;
	player: ClipPlayer;
	onMark: (clip: PersonClip, verdict: "yes" | "no") => void;
}

function Clip({ clip, name, playable, player, onMark }: ClipProps) {
	const hint = clip.check && (clip.sounds_like ? `Sounds like ${clip.sounds_like}` : "May be someone else");
	return (
		<li className="flex items-center gap-2 py-2 sm:gap-3">
			<PlayButton clip={clip.id} player={player} label={`Play clip at ${clock(clip.start)}`} disabled={!playable} />
			<div className="min-w-0 flex-1">
				<p className="line-clamp-2 text-sm text-[var(--text-primary)]">{clip.quote ? `“${clip.quote}”` : "No words"}</p>
				<p className="text-xs text-[var(--text-secondary)]">
					{clock(clip.start)}
					{hint && <span className="font-medium text-[var(--text-primary)]"> · {hint}</span>}
				</p>
			</div>
			<div className="flex shrink-0 gap-1">
				<Button
					variant="outline"
					size="icon"
					className={clip.verdict === "yes" ? "h-11 w-11 border-[var(--success)] bg-[var(--success-translucent)]" : "h-11 w-11"}
					aria-label={`Yes, this is ${name}`}
					aria-pressed={clip.verdict === "yes"}
					onClick={() => onMark(clip, "yes")}
				>
					<Check className="h-4 w-4" />
				</Button>
				{clip.verdict !== "no" && (
					<Button variant="outline" size="icon" className="h-11 w-11" aria-label={`No, this is not ${name}`} onClick={() => onMark(clip, "no")}>
						<X className="h-4 w-4" />
					</Button>
				)}
			</div>
		</li>
	);
}

interface RemovedBarProps {
	text: string;
	onGive: (name: string) => void;
	onUndo: () => void;
	onClose: () => void;
}

/** After a No: take it back, or say who it is instead. */
function RemovedBar({ text, onGive, onUndo, onClose }: RemovedBarProps) {
	const [name, setName] = useState("");
	return (
		<div className="fixed inset-x-0 bottom-0 z-40 border-t border-[var(--border-subtle)] bg-[var(--bg-card)] p-3 shadow-[var(--shadow-float)]">
			<div className="mx-auto w-full max-w-[912px]">
				<div className="flex items-center gap-2">
					<p role="status" className="min-w-0 flex-1 truncate text-sm font-medium text-[var(--text-primary)]">{text}</p>
					<Button size="lg" variant="ghost" onClick={onUndo}>Undo</Button>
					<Button variant="ghost" size="icon" className="h-10 w-10" aria-label="Close" onClick={onClose}><X className="h-4 w-4" /></Button>
				</div>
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
			</div>
		</div>
	);
}
