import { useCallback, useEffect, useRef, useState } from "react";
import { Check, Loader2, Pencil, Play, Square, Trash2, X } from "lucide-react";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
	useVoiceChange,
	useVoiceClip,
	useVoices,
	type KnownPerson,
	type UnnamedVoice,
} from "@/features/transcription/hooks/useVoices";

const PEOPLE_LIST = "voice-people";

interface VoicesDialogProps {
	open: boolean;
	onOpenChange: (open: boolean) => void;
}

export function VoicesDialog({ open, onOpenChange }: VoicesDialogProps) {
	const { data: voices, isLoading } = useVoices();
	const change = useVoiceChange();
	const player = useVoicePlayer(open);
	const busy = change.isPending;
	const error = change.error?.message ?? player.error;
	const [named, setNamed] = useState("");

	useEffect(() => {
		if (!open) setNamed("");
	}, [open]);

	const nameVoice = (voice: UnnamedVoice, name: string) => {
		setNamed("");
		change.mutate({ method: "POST", path: "name", body: { id: voice.ids[0], name } }, {
			onSuccess: ({ people }) => {
				const wanted = name.trim().replace(/\s+/g, " ").toLowerCase();
				const person = people.find((p) => p.name.toLowerCase() === wanted);
				if (person) setNamed(`${person.name} is now named in ${count(person.recordings, "recording")}.`);
			},
		});
	};

	return (
		<Dialog open={open} onOpenChange={onOpenChange}>
			<DialogContent
				className="flex max-h-[85dvh] flex-col p-4 sm:max-w-xl sm:p-6"
				onOpenAutoFocus={(e) => e.preventDefault()} // do not open the phone keyboard
			>
				<DialogHeader className="pr-6">
					<DialogTitle>Who is speaking?</DialogTitle>
					<DialogDescription>
						Name a voice once. Scriberr then names it in your other recordings when it is at least 90% sure.
					</DialogDescription>
				</DialogHeader>

				{named && !error && <p role="status" className="text-sm font-medium text-[var(--text-primary)]">{named}</p>}
				{error && <p role="alert" className="text-sm text-[var(--error)]">{error}</p>}
				{isLoading && <Loader2 className="mx-auto h-6 w-6 animate-spin" />}
				{!isLoading && !voices && (
					<p className="text-sm text-[var(--text-secondary)]">Voice learning is not available on this server.</p>
				)}

				{voices && (
					<div className="-mx-1 min-h-0 space-y-4 overflow-y-auto overflow-x-hidden px-1">
						<datalist id={PEOPLE_LIST}>
							{voices.people.map((p) => <option key={p.id} value={p.name} />)}
						</datalist>

						{voices.unnamed.length === 0 && (
							<p className="py-4 text-center text-sm text-[var(--text-secondary)]">
								Every voice has a name.
							</p>
						)}
						<ul className="space-y-3">
							{voices.unnamed.map((voice) => (
								<VoiceCard
									key={voice.ids[0]}
									voice={voice}
									busy={busy}
									playing={player.playing === voice.ids[0]}
									onPlay={() => player.toggle(voice.ids[0])}
									onName={(name) => nameVoice(voice, name)}
									onReject={(personId) => change.mutate({ method: "POST", path: "reject", body: { ids: voice.ids, person_id: personId } })}
									onIgnore={() => change.mutate({ method: "POST", path: "ignore", body: { ids: voice.ids } })}
								/>
							))}
						</ul>

						{voices.waiting > 0 && (
							<p className="flex items-center gap-2 text-sm text-[var(--text-secondary)]">
								<Loader2 className="h-4 w-4 animate-spin" />
								Listening to {count(voices.waiting, "more recording")}
							</p>
						)}

						{voices.people.length > 0 && (
							<section>
								<h3 className="mb-2 text-sm font-semibold text-[var(--text-primary)]">People Scriberr knows</h3>
								<ul className="divide-y divide-[var(--border-subtle)]">
									{voices.people.map((person) => (
										<PersonRow
											key={person.id}
											person={person}
											busy={busy}
											onRename={(name) => change.mutateAsync({ method: "PUT", path: `people/${person.id}`, body: { name } })}
											onForget={() => change.mutate({ method: "DELETE", path: `people/${person.id}` })}
										/>
									))}
								</ul>
							</section>
						)}
					</div>
				)}
			</DialogContent>
		</Dialog>
	);
}

interface VoiceCardProps {
	voice: UnnamedVoice;
	busy: boolean;
	playing: boolean;
	onPlay: () => void;
	onName: (name: string) => void;
	onReject: (personId: number) => void;
	onIgnore: () => void;
}

function VoiceCard({ voice, busy, playing, onPlay, onName, onReject, onIgnore }: VoiceCardProps) {
	const [name, setName] = useState("");
	const { suggestion } = voice;

	return (
		<li className="rounded-[var(--radius-card)] border border-[var(--border-subtle)] p-3">
			<div className="flex items-start gap-3">
				<Button
					size="icon"
					variant="outline"
					className="h-11 w-11 shrink-0 rounded-full"
					onClick={onPlay}
					aria-label={playing ? "Stop" : "Play this voice"}
				>
					{playing ? <Square className="h-4 w-4" /> : <Play className="h-4 w-4" />}
				</Button>
				<div className="min-w-0 flex-1">
					{voice.quote && <p className="line-clamp-2 text-sm text-[var(--text-primary)]">“{voice.quote}”</p>}
					<p className="truncate text-xs text-[var(--text-secondary)]">
						{voice.title}
						{voice.recordings > 1 && ` and ${count(voice.recordings - 1, "more recording")}`}
					</p>
				</div>
			</div>

			{suggestion ? (
				<div className="mt-3 flex flex-wrap items-center gap-2">
					<p className="min-w-0 flex-1 text-sm text-[var(--text-primary)]">
						Is this <strong>{suggestion.name}</strong>?{" "}
						<span className="text-[var(--text-secondary)]">{suggestion.percent}% match</span>
					</p>
					<Button variant="outline" disabled={busy} onClick={() => onReject(suggestion.person_id)}>
						<X className="h-4 w-4" /> No
					</Button>
					<Button variant="brand" disabled={busy} onClick={() => onName(suggestion.name)}>
						<Check className="h-4 w-4" /> Confirm
					</Button>
				</div>
			) : (
				<form
					className="mt-3 flex items-center gap-2"
					onSubmit={(e) => {
						e.preventDefault();
						onName(name);
					}}
				>
					<Input
						className="min-w-0 flex-1"
						value={name}
						onChange={(e) => setName(e.target.value)}
						list={PEOPLE_LIST}
						maxLength={100}
						placeholder="Name"
						aria-label={`Name for ${voice.speaker} in ${voice.title}`}
					/>
					<Button type="button" variant="ghost" disabled={busy} onClick={onIgnore}>Skip</Button>
					<Button type="submit" variant={name.trim() ? "brand" : "outline"} disabled={busy || !name.trim()}>Save</Button>
				</form>
			)}
		</li>
	);
}

interface PersonRowProps {
	person: KnownPerson;
	busy: boolean;
	onRename: (name: string) => Promise<unknown>;
	onForget: () => void;
}

function PersonRow({ person, busy, onRename, onForget }: PersonRowProps) {
	const [mode, setMode] = useState<"view" | "rename" | "forget">("view");
	const [name, setName] = useState(person.name);

	if (mode === "rename") {
		return (
			<li className="py-2">
				<form
					className="flex items-center gap-2"
					onSubmit={(e) => {
						e.preventDefault();
						onRename(name).then(() => setMode("view"), () => { /* the dialog shows the error */ });
					}}
				>
					<Input className="min-w-0 flex-1" autoFocus value={name} maxLength={100} onChange={(e) => setName(e.target.value)} aria-label={`New name for ${person.name}`} />
					<Button type="button" variant="ghost" onClick={() => setMode("view")}>Cancel</Button>
					<Button type="submit" variant={name.trim() ? "brand" : "outline"} disabled={busy || !name.trim()}>Save</Button>
				</form>
			</li>
		);
	}
	if (mode === "forget") {
		return (
			<li className="flex flex-wrap items-center gap-2 py-2">
				<p className="min-w-0 flex-1 text-sm">Forget how {person.name} sounds? Names in recordings stay.</p>
				<Button variant="ghost" onClick={() => setMode("view")}>Cancel</Button>
				<Button variant="outline" className="border-[var(--error)] text-[var(--error)]" disabled={busy} onClick={onForget}>Forget</Button>
			</li>
		);
	}
	return (
		<li className="flex items-center gap-1 py-1">
			<div className="min-w-0 flex-1">
				<p className="truncate text-sm font-medium text-[var(--text-primary)]">{person.name}</p>
				<p className="text-xs text-[var(--text-secondary)]">{count(person.recordings, "recording")}</p>
			</div>
			<Button
				variant="ghost"
				size="icon"
				className="h-10 w-10"
				aria-label={`Rename ${person.name}`}
				onClick={() => {
					setName(person.name);
					setMode("rename");
				}}
			>
				<Pencil className="h-4 w-4" />
			</Button>
			<Button variant="ghost" size="icon" className="h-10 w-10" aria-label={`Forget ${person.name}`} onClick={() => setMode("forget")}>
				<Trash2 className="h-4 w-4" />
			</Button>
		</li>
	);
}

/** Plays one clip at a time and stops when the dialog closes. */
function useVoicePlayer(open: boolean) {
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

	useEffect(() => {
		if (!open) stop();
		return stop;
	}, [open, stop]);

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
			setError(e instanceof Error ? e.message : "This voice cannot be played");
		}
	};

	return { playing, error, toggle };
}

function count(n: number, noun: string) {
	return `${n} ${noun}${n === 1 ? "" : "s"}`;
}
