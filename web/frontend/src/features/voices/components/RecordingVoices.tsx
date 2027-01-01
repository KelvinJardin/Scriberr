import { Link } from "react-router-dom";
import { ChevronRight, Loader2, Play } from "lucide-react";
import { Button } from "@/components/ui/button";
import { PlayButton } from "@/features/voices/components/PlayButton";
import { useClipPlayer } from "@/features/voices/hooks/useClipPlayer";
import { useRecordingVoices, useVoiceChecks, type RecordingVoice } from "@/features/voices/hooks/useVoices";

/** Who speaks in a recording, with the questions about it. */
export function RecordingVoices({ jobId }: { jobId: string }) {
	const { data: recording } = useRecordingVoices(jobId);
	const { data: checks } = useVoiceChecks(jobId);
	const player = useClipPlayer();
	if (!recording) return null;
	const voices = recording.voices.filter((v) => v.clips.length > 0);
	if (voices.length === 0 && recording.read) return null;

	return (
		<section className="glass-card rounded-[var(--radius-card)] border-[var(--border-subtle)] p-4 shadow-[var(--shadow-card)] md:p-6">
			<h2 className="text-lg font-semibold text-[var(--text-primary)]">Voices</h2>
			{!recording.read && (
				<p className="mt-1 flex items-center gap-2 text-sm text-[var(--text-secondary)]">
					<Loader2 className="h-4 w-4 animate-spin" /> Listening to the voices
				</p>
			)}
			{player.error && <p role="alert" className="mt-1 text-sm text-[var(--error)]">{player.error}</p>}
			{checks && checks.length > 0 && (
				<Button variant="brand" className="mt-3 h-12 w-full text-base" asChild>
					<Link to={`/voices/check?recording=${jobId}`}><Play className="h-4 w-4" /> Play all and choose ({checks.length})</Link>
				</Button>
			)}
			<ul className="mt-2 divide-y divide-[var(--border-subtle)]">
				{voices.map((voice) => (
					<li key={voice.id} className="flex items-center gap-3 py-2">
						<PlayButton clip={voice.clips[0]} player={player} label={`Play ${voice.name || "this voice"}`} />
						<VoiceLink voice={voice} jobId={jobId} me={recording.me} />
					</li>
				))}
			</ul>
		</section>
	);
}

function VoiceLink({ voice, jobId, me }: { voice: RecordingVoice; jobId: string; me: string }) {
	const state = {
		known: voice.confirmed ? "Confirmed" : `${voice.match}% match`,
		unsure: `Not sure, ${voice.match}% match`,
		unknown: "No name yet",
	}[voice.certainty];
	const text = (
		<span className="min-w-0 flex-1">
			<span className="block truncate font-medium text-[var(--text-primary)]">
				{voice.name ? `${voice.name}${voice.certainty === "unsure" ? "?" : ""}` : "Unknown"}
				{voice.name && voice.name === me && " (you)"}
			</span>
			<span className="block text-xs text-[var(--text-secondary)]">{state}</span>
		</span>
	);
	// Clips can only be swiped for someone the voice is named after.
	if (!voice.named) return <span className="flex min-h-11 min-w-0 flex-1 items-center px-2">{text}</span>;
	return (
		<Link
			to={voice.unheard > 0 ? `/voices/${voice.person_id}/check?recording=${jobId}&sure` : `/voices/${voice.person_id}`}
			aria-label={`Check the clips of ${voice.name}`}
			className="flex min-h-11 min-w-0 flex-1 items-center gap-2 rounded-[var(--radius-btn)] px-2 hover:bg-[var(--secondary)]"
		>
			{text}
			<ChevronRight className="h-4 w-4 shrink-0 text-[var(--text-secondary)]" />
		</Link>
	);
}
