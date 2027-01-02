import { useState } from "react";
import { Link } from "react-router-dom";
import { ChevronRight, Loader2, Play } from "lucide-react";
import { Header } from "@/components/Header";
import { Button } from "@/components/ui/button";
import { MainLayout } from "@/components/layout/MainLayout";
import { DoubtCard, VoiceCard } from "@/features/voices/components/VoiceCards";
import { useClipPlayer } from "@/features/voices/hooks/useClipPlayer";
import { useVoiceChange, useVoiceChecks, useVoices } from "@/features/voices/hooks/useVoices";
import { count, findPerson, PEOPLE_LIST } from "@/features/voices/utils";

const headingClass = "mb-3 text-lg font-semibold text-[var(--text-primary)]";

export function VoicesPage() {
	const { data: voices, isLoading, error: loadError } = useVoices();
	const { data: checks } = useVoiceChecks();
	const change = useVoiceChange();
	const player = useClipPlayer();
	const [named, setNamed] = useState("");
	const busy = change.isPending;
	const error = change.error?.message ?? player.error ?? loadError?.message;

	const nameVoice = (id: number, name: string) => {
		setNamed("");
		player.stop();
		change.mutate({ method: "POST", path: "name", body: { id, name } }, {
			onSuccess: ({ people }) => {
				const person = findPerson(people, name);
				if (person) setNamed(`${person.name} is now named in ${count(person.recordings, "recording")}.`);
			},
		});
	};
	const post = (path: string, body: unknown) => {
		setNamed("");
		player.stop();
		change.mutate({ method: "POST", path, body });
	};

	return (
		<MainLayout header={<Header />}>
			<h1 className="font-display text-2xl font-bold text-[var(--text-primary)]">Voices</h1>
			<p className="mt-1 text-[var(--text-secondary)]">
				Name a voice once. Scriberr then names it in your other recordings when it is at least 90% sure.
			</p>

			<div className="sticky top-0 z-30 mt-4 min-h-6 bg-[var(--bg-main)] text-sm" aria-live="polite">
				{error
					? <p className="py-2 text-[var(--error)]">{error}</p>
					: named && <p className="py-2 font-medium text-[var(--text-primary)]">{named}</p>}
			</div>
			{isLoading && <Loader2 className="mx-auto h-6 w-6 animate-spin" />}
			{voices === null && <p className="text-[var(--text-secondary)]">Voice learning is not available on this server.</p>}

			{voices && (
				<div className="mt-2 space-y-8">
					<datalist id={PEOPLE_LIST}>
						{voices.people.map((p) => <option key={p.id} value={p.name} />)}
					</datalist>

					{checks && checks.length > 0 && (
						<Button variant="brand" className="h-12 w-full text-base" asChild>
							<Link to="/voices/check"><Play className="h-4 w-4" /> Play all and choose ({checks.length})</Link>
						</Button>
					)}

					{voices.waiting > 0 && (
						<p className="flex items-center gap-2 text-sm text-[var(--text-secondary)]">
							<Loader2 className="h-4 w-4 animate-spin" />
							Listening to {count(voices.waiting, "more recording")}
						</p>
					)}

					{voices.doubts.length > 0 && (
						<section>
							<h2 className={headingClass}>Check these names</h2>
							<ul className="space-y-3">
								{voices.doubts.map((doubt) => (
									<DoubtCard key={doubt.id} doubt={doubt} busy={busy} player={player} onName={(name) => nameVoice(doubt.id, name)} />
								))}
							</ul>
						</section>
					)}

					<section>
						<h2 className={headingClass}>
							{voices.unnamed.length > 0 ? `Who is speaking? (${voices.unnamed.length})` : "Every voice has a name"}
						</h2>
						<ul className="space-y-3">
							{voices.unnamed.map((voice) => (
								<VoiceCard
									key={voice.ids[0]}
									voice={voice}
									busy={busy}
									player={player}
									onName={(name) => nameVoice(voice.ids[0], name)}
									onReject={(personId) => post("reject", { ids: voice.ids, person_id: personId })}
									onIgnore={() => post("ignore", { ids: voice.ids })}
								/>
							))}
						</ul>
					</section>

					{voices.people.length > 0 && (
						<section>
							<h2 className={headingClass}>People</h2>
							<ul className="divide-y divide-[var(--border-subtle)] rounded-[var(--radius-card)] border border-[var(--border-subtle)] bg-[var(--bg-card)]">
								{voices.people.map((person) => (
									<li key={person.id}>
										<Link
											to={`/voices/${person.id}`}
											className="flex min-h-14 items-center gap-3 rounded-[var(--radius-card)] px-4 py-2 hover:bg-[var(--secondary)]"
										>
											<div className="min-w-0 flex-1">
												<p className="truncate font-medium text-[var(--text-primary)]">{person.name}{person.me && " (you)"}</p>
												<p className="text-xs text-[var(--text-secondary)]">{count(person.recordings, "recording")}</p>
											</div>
											{person.to_check > 0 && (
												<span className="shrink-0 rounded-full bg-[var(--warning-translucent)] px-2.5 py-1 text-xs font-medium text-[var(--text-primary)]">
													{person.to_check} to check
												</span>
											)}
											<ChevronRight className="h-4 w-4 shrink-0 text-[var(--text-secondary)]" />
										</Link>
									</li>
								))}
							</ul>
							<Button size="lg" variant="outline" className="mt-3" asChild>
								<Link to="/voices/accuracy">Test how well voices are named</Link>
							</Button>
						</section>
					)}
				</div>
			)}
		</MainLayout>
	);
}
