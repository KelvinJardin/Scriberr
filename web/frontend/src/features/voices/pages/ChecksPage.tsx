import { useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { CircleHelp, Loader2, SkipForward } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { CheckLayout, ClipFace } from "@/features/voices/components/CheckLayout";
import { useAutoplay, useClipPlayer } from "@/features/voices/hooks/useClipPlayer";
import { useClipAnswer, useVoiceChange, useVoiceChecks, useVoices, type VoiceCheck } from "@/features/voices/hooks/useVoices";

const keyOf = (check: VoiceCheck) => (check.voice ? `voice-${check.voice}` : `clip-${check.clips[0]}`);

/** Who is this? One question at a time, for all people, in all recordings or in one. */
export function ChecksPage() {
	const recording = useSearchParams()[0].get("recording") ?? "";
	const back = recording ? `/audio/${recording}` : "/voices";
	const { data: checks, isLoading, error: loadError } = useVoiceChecks(recording);
	const { data: voices } = useVoices();
	const nameVoice = useVoiceChange();
	const nameClip = useClipAnswer(0);
	const player = useClipPlayer();
	const [done, setDone] = useState<string[]>([]);
	const [shown, setShown] = useState<VoiceCheck | null>(null);
	const [last, setLast] = useState<{ check: VoiceCheck; skipped: boolean } | null>(null);
	const [example, setExample] = useState(0);

	// An answer can settle other questions, so the list changes. The question on screen stays.
	const open = (checks ?? []).filter((c) => !done.includes(keyOf(c)));
	const current = shown && !done.includes(keyOf(shown)) ? shown : open.at(0) ?? null;
	if (current !== shown) setShown(current);
	const next = open.find((c) => !current || keyOf(c) !== keyOf(current));
	const clip = current?.clips[example % current.clips.length];
	useAutoplay(player, clip, next?.clips[0]);

	const finish = (check: VoiceCheck, skipped: boolean) => {
		player.stop();
		setDone((old) => [...old, keyOf(check)]);
		setLast({ check, skipped });
		setExample(0);
	};
	const reopen = (check: VoiceCheck) => {
		setDone((old) => old.filter((key) => key !== keyOf(check)));
		setShown(check);
		setLast(null);
		setExample(0);
	};
	const choose = (name: string) => {
		if (!current) return;
		const failed = { onError: () => reopen(current) };
		if (current.voice) nameVoice.mutate({ method: "POST", path: "name", body: { id: current.voice, name } }, failed);
		else nameClip.mutate({ clip: current.clips[0], verdict: "yes", name }, failed);
		finish(current, false);
	};
	const dontKnow = (check: VoiceCheck) => {
		nameVoice.mutate({ method: "POST", path: "ignore", body: { ids: [check.voice] } }, { onError: () => reopen(check) });
		finish(check, false);
	};
	const undo = ({ check, skipped }: { check: VoiceCheck; skipped: boolean }) => {
		if (!skipped) {
			if (check.voice) nameVoice.mutate({ method: "POST", path: "undo", body: { id: check.voice } });
			else nameClip.mutate({ clip: check.clips[0], verdict: "" });
		}
		reopen(check);
	};

	const others = (voices?.people ?? []).map((p) => p.name).filter((name) => !current?.options.includes(name));
	return (
		<CheckLayout
			back={back}
			title="Who is this?"
			left={open.length}
			error={nameVoice.error?.message ?? nameClip.error?.message ?? player.error ?? loadError?.message}
			onUndo={last ? () => undo(last) : undefined}
		>
			{isLoading && <Loader2 className="mx-auto h-6 w-6 animate-spin" />}
			{current && clip !== undefined && (
				<div key={keyOf(current)}>
					<ClipFace
						clip={clip}
						quote={example % current.clips.length === 0 ? current.quote : "Another clip of the same voice"}
						title={`${current.title} · ${new Date(current.date).toLocaleDateString(undefined, { dateStyle: "medium" })}`}
						about={[current.person && `Named ${current.person} now`, current.voice && "Names this voice in the whole recording"].filter(Boolean).join(" · ")}
						player={player}
					/>
					<Choices options={current.options} now={current.person} others={others} onChoose={choose} />
					{current.unknown && (
						<Button variant="outline" className="mt-3 h-14 w-full text-base" onClick={() => dontKnow(current)}>
							<CircleHelp className="h-5 w-5" /> Don't know
						</Button>
					)}
					<div className="mt-3 flex justify-center gap-2">
						{current.clips.length > 1 && (
							<Button size="lg" variant="ghost" onClick={() => setExample(example + 1)}>Play another clip</Button>
						)}
						<Button size="lg" variant="ghost" onClick={() => finish(current, true)}><SkipForward className="h-4 w-4" /> Skip</Button>
					</div>
				</div>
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

const NEW = "\n"; // not a possible name

interface ChoicesProps {
	options: string[];
	now: string;
	others: string[];
	onChoose: (name: string) => void;
}

/** The likely people as buttons, everyone else in a list. */
function Choices({ options, now, others, onChoose }: ChoicesProps) {
	const [typing, setTyping] = useState(false);
	const [name, setName] = useState("");
	if (typing) {
		return (
			<form
				className="mt-5 flex items-center gap-2"
				onSubmit={(e) => {
					e.preventDefault();
					onChoose(name);
				}}
			>
				<Input className="h-12 min-w-0 flex-1" autoFocus value={name} maxLength={100} onChange={(e) => setName(e.target.value)} placeholder="Name" aria-label="Name of the new person" />
				<Button type="button" size="lg" variant="ghost" onClick={() => setTyping(false)}>Cancel</Button>
				<Button type="submit" size="lg" variant="brand" disabled={!name.trim()}>Save</Button>
			</form>
		);
	}
	return (
		<div className="mt-5 grid grid-cols-2 gap-3">
			{options.map((option) => (
				<Button
					key={option}
					variant="outline"
					className={option === now ? "h-14 border-[var(--brand-solid)] text-base" : "h-14 text-base"}
					onClick={() => onChoose(option)}
				>
					<span className="truncate">{option}</span>
				</Button>
			))}
			<select
				className="h-14 w-full rounded-[var(--radius-btn)] border border-[var(--border-subtle)] bg-[var(--bg-card)] px-3 text-center text-base font-medium text-[var(--text-primary)]"
				aria-label="Other person"
				value=""
				onChange={(e) => (e.target.value === NEW ? setTyping(true) : onChoose(e.target.value))}
			>
				<option value="" disabled>Other…</option>
				{others.map((other) => <option key={other} value={other}>{other}</option>)}
				<option value={NEW}>New person…</option>
			</select>
		</div>
	);
}
