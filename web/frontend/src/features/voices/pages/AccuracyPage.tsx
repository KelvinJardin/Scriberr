import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { ArrowLeft, Loader2 } from "lucide-react";
import { Header } from "@/components/Header";
import { MainLayout } from "@/components/layout/MainLayout";
import { Button } from "@/components/ui/button";
import { PlayButton } from "@/features/voices/components/PlayButton";
import { useClipPlayer } from "@/features/voices/hooks/useClipPlayer";
import { useAccuracy, type Score, type TestVoice } from "@/features/voices/hooks/useVoices";
import { count } from "@/features/voices/utils";

const headingClass = "mb-3 text-lg font-semibold text-[var(--text-primary)]";
const boxClass = "rounded-[var(--radius-card)] border border-[var(--border-subtle)] bg-[var(--bg-card)]";

const deviceNames: Record<string, string> = { glasses: "Glasses", phone: "Phone", "work-pc": "Work PC", unknown: "Unknown device" };

/** How well Scriberr would name the voices that the user already named. */
export function AccuracyPage() {
	const { data, isLoading, error } = useAccuracy();
	const player = useClipPlayer();
	const tested = data ? data.total.right + data.total.unsure + data.total.wrong : 0;
	return (
		<MainLayout header={<Header />}>
			<div className="flex items-center gap-2">
				<Button size="icon" variant="ghost" className="h-11 w-11" asChild>
					<Link to="/voices" aria-label="Back"><ArrowLeft className="h-5 w-5" /></Link>
				</Button>
				<h1 className="font-display text-2xl font-bold text-[var(--text-primary)]">Voice accuracy</h1>
			</div>
			<p className="mt-1 text-[var(--text-secondary)]">
				Scriberr names every voice you confirmed again, as if it never heard that recording. Nothing changes.
			</p>
			{(error ?? player.error) && <p role="alert" className="py-2 text-sm text-[var(--error)]">{error?.message ?? player.error}</p>}
			{isLoading && <Loader2 className="mx-auto mt-6 h-6 w-6 animate-spin" />}
			{data && (
				<div className="mt-4 space-y-8">
					<dl className={`grid grid-cols-3 divide-x divide-[var(--border-subtle)] ${boxClass}`}>
						<Figure label="Right" value={data.total.right} />
						<Figure label="Not sure, asks you" value={data.total.unsure} />
						<Figure label="Wrong name" value={data.total.wrong} bad={data.total.wrong > 0} />
					</dl>
					<ul className="list-disc space-y-1 pl-5 text-sm text-[var(--text-primary)]">
						<li>{count(tested, "voice")} tested. {data.total.untested > 0 && `${data.total.untested} could not be tested: you named these people in one recording only.`}</li>
						<li>
							{data.strangers_named === 0
								? `No stranger got a name: with each person removed from memory, all ${count(data.strangers, "voice")} stayed unnamed.`
								: `With the person removed from memory, ${data.strangers_named} of ${count(data.strangers, "voice")} got the name of someone else.`}
						</li>
						<li>Lowest match with the right person: {data.lowest_own}%. Highest match with someone else: {data.highest_other}%. Names are given from 90%.</li>
					</ul>

					<ScoreTable title="People" first="Name" rows={data.people} />
					<ScoreTable title="Devices" first="Device" rows={data.devices.map((d) => ({ ...d, name: deviceNames[d.name] ?? d.name }))} />

					{data.problems.length > 0 && (
						<section>
							<h2 className={headingClass}>Not named right</h2>
							<ul className={`divide-y divide-[var(--border-subtle)] ${boxClass}`}>
								{data.problems.map((p) => (
									<li key={`${p.kind}-${p.job_id}-${p.clips[0]}`} className="flex items-center gap-3 px-4 py-2">
										<PlayButton clip={p.clips[0]} player={player} label={`Play ${p.name}`} />
										<div className="min-w-0 flex-1">
											<p className="font-medium text-[var(--text-primary)]">{explain(p)}</p>
											<Link className="block truncate text-xs text-[var(--text-secondary)] underline" to={`/audio/${p.job_id}`}>{p.title}</Link>
										</div>
									</li>
								))}
							</ul>
						</section>
					)}
				</div>
			)}
		</MainLayout>
	);
}

function explain({ kind, name, like, match, seconds }: TestVoice) {
	const short = seconds < 10 ? ` Only ${Math.round(seconds)} seconds of speech.` : "";
	switch (kind) {
		case "wrong": return `${name} would be named ${like} (${match}%).`;
		case "stranger": return `If you did not know ${name}, the name would be ${like} (${match}%).`;
		default: return like === name ? `${name}: ${match}% match.${short}` : `${name}: not recognised.${short}`;
	}
}

function Figure({ label, value, bad }: { label: ReactNode; value: number; bad?: boolean }) {
	return (
		<div className="flex flex-col-reverse justify-end p-4 text-center">
			<dt className="text-xs text-[var(--text-secondary)]">{label}</dt>
			<dd className={`text-3xl font-bold ${bad ? "text-[var(--error)]" : "text-[var(--text-primary)]"}`}>{value}</dd>
		</div>
	);
}

function ScoreTable({ title, first, rows }: { title: string; first: string; rows: Score[] }) {
	if (rows.length === 0) return null;
	return (
		<section>
			<h2 className={headingClass}>{title}</h2>
			<div className={boxClass}>
				<table className="w-full text-sm text-[var(--text-primary)]">
					<thead className="text-left text-xs text-[var(--text-secondary)]">
						<tr>
							<th className="px-4 py-2 font-medium">{first}</th>
							{["Right", "Not sure", "Wrong", "Not tested"].map((h) => <th key={h} className="px-1.5 py-2 text-right font-medium last:pr-4 sm:px-2">{h}</th>)}
						</tr>
					</thead>
					<tbody className="divide-y divide-[var(--border-subtle)]">
						{rows.map((r) => (
							<tr key={r.name}>
								<td className="w-2/5 max-w-0 truncate py-2 pl-4 pr-1 font-medium sm:w-1/2 sm:pr-4">{r.name}</td>
								{[r.right, r.unsure, r.wrong, r.untested].map((n, i) => (
									<td key={i} className={`px-1.5 py-2 text-right sm:px-2 tabular-nums last:pr-4 ${i === 2 && n > 0 ? "font-bold text-[var(--error)]" : n === 0 ? "text-[var(--text-secondary)]" : ""}`}>{n}</td>
								))}
							</tr>
						))}
					</tbody>
				</table>
			</div>
		</section>
	);
}
