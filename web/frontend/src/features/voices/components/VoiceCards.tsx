import { useState } from "react";
import { Link } from "react-router-dom";
import { Check, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import type { ClipPlayer } from "@/features/voices/hooks/useClipPlayer";
import type { Doubt, UnnamedVoice } from "@/features/voices/hooks/useVoices";
import { count, PEOPLE_LIST } from "@/features/voices/utils";
import { PlayButton } from "./PlayButton";

interface SampleProps {
	clips: number[];
	quote: string;
	jobId: string;
	title: string;
	more?: string;
	player: ClipPlayer;
}

/** Example clips of a voice, with the words of the first one. */
function Sample({ clips, quote, jobId, title, more, player }: SampleProps) {
	return (
		<>
			<div className="flex items-start gap-3">
				<PlayButton clip={clips[0]} player={player} label="Play this voice" />
				<div className="min-w-0 flex-1">
					{quote && <p className="line-clamp-2 text-sm text-[var(--text-primary)]">“{quote}”</p>}
					<p className="truncate text-xs text-[var(--text-secondary)]">
						<Link to={`/audio/${jobId}`} className="underline-offset-4 hover:underline">{title}</Link>
						{more}
					</p>
				</div>
			</div>
			{clips.length > 1 && (
				<div className="mt-2 flex items-center gap-2">
					<span className="text-xs text-[var(--text-secondary)]">More clips</span>
					{clips.slice(1).map((clip, i) => (
						<PlayButton key={clip} clip={clip} player={player} label={`Play clip ${i + 2}`} text={String(i + 2)} />
					))}
				</div>
			)}
		</>
	);
}

const cardClass = "rounded-[var(--radius-card)] border border-[var(--border-subtle)] bg-[var(--bg-card)] p-3 sm:p-4";

interface VoiceCardProps {
	voice: UnnamedVoice;
	busy: boolean;
	player: ClipPlayer;
	onName: (name: string) => void;
	onReject: (personId: number) => void;
	onIgnore: () => void;
}

export function VoiceCard({ voice, busy, player, onName, onReject, onIgnore }: VoiceCardProps) {
	const [name, setName] = useState("");
	const { suggestion } = voice;

	return (
		<li className={cardClass}>
			<Sample
				clips={voice.clips}
				quote={voice.quote}
				jobId={voice.job_id}
				title={voice.title}
				more={voice.recordings > 1 ? ` and ${count(voice.recordings - 1, "more recording")}` : ""}
				player={player}
			/>
			{suggestion ? (
				<div className="mt-3 flex flex-wrap items-center gap-2">
					<p className="min-w-0 flex-1 text-sm text-[var(--text-primary)]">
						Is this <strong>{suggestion.name}</strong>?{" "}
						<span className="text-[var(--text-secondary)]">{suggestion.percent}% match</span>
					</p>
					<Button size="lg" variant="outline" disabled={busy} onClick={() => onReject(suggestion.person_id)}>
						<X className="h-4 w-4" /> No
					</Button>
					<Button size="lg" variant="brand" disabled={busy} onClick={() => onName(suggestion.name)}>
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
						className="h-10 min-w-0 flex-1"
						value={name}
						onChange={(e) => setName(e.target.value)}
						list={PEOPLE_LIST}
						maxLength={100}
						placeholder="Name"
						aria-label={`Name for ${voice.speaker} in ${voice.title}`}
					/>
					<Button type="button" size="lg" variant="ghost" disabled={busy} onClick={onIgnore}>Don't know</Button>
					<Button type="submit" size="lg" variant={name.trim() ? "brand" : "outline"} disabled={busy || !name.trim()}>Save</Button>
				</form>
			)}
		</li>
	);
}

interface DoubtCardProps {
	doubt: Doubt;
	busy: boolean;
	player: ClipPlayer;
	onName: (name: string) => void;
}

export function DoubtCard({ doubt, busy, player, onName }: DoubtCardProps) {
	return (
		<li className={cardClass}>
			<Sample clips={doubt.clips} quote={doubt.quote} jobId={doubt.job_id} title={doubt.title} player={player} />
			<p className="mt-3 text-sm text-[var(--text-primary)]">
				Named <strong>{doubt.name}</strong>, but sounds like <strong>{doubt.sounds_like.name}</strong>{" "}
				<span className="text-[var(--text-secondary)]">({doubt.sounds_like.percent}% match)</span>
			</p>
			<div className="mt-2 flex flex-wrap justify-end gap-2">
				<Button size="lg" variant="outline" disabled={busy} onClick={() => onName(doubt.name)}>Keep {doubt.name}</Button>
				<Button size="lg" variant="brand" disabled={busy} onClick={() => onName(doubt.sounds_like.name)}>
					Change to {doubt.sounds_like.name}
				</Button>
			</div>
		</li>
	);
}
