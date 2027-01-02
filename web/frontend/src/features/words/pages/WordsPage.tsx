import { useState } from "react";
import { Link } from "react-router-dom";
import { Loader2, Play, X } from "lucide-react";
import { Header } from "@/components/Header";
import { MainLayout } from "@/components/layout/MainLayout";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useWordChange, useWords, type Term } from "@/features/words/hooks/useWords";

const headingClass = "mb-3 text-lg font-semibold text-[var(--text-primary)]";

/** The names and terms that Scriberr listens for. */
export function WordsPage() {
	const { data: words, isLoading, error: loadError } = useWords();
	const change = useWordChange();
	const [text, setText] = useState("");
	const error = change.error?.message ?? loadError?.message;
	const own = words?.terms.filter((t) => !t.ignored) ?? [];
	const ignored = words?.terms.filter((t) => t.ignored) ?? [];
	const remove = (term: Term) => change.mutate({ method: "DELETE", path: `/terms/${term.id}` });

	return (
		<MainLayout header={<Header />}>
			<h1 className="font-display text-2xl font-bold text-[var(--text-primary)]">Dictionary</h1>
			<p className="mt-1 text-[var(--text-secondary)]">Scriberr listens for these names and terms in every new recording.</p>
			{error && <p role="alert" className="py-2 text-sm text-[var(--error)]">{error}</p>}
			{isLoading && <Loader2 className="mx-auto mt-6 h-6 w-6 animate-spin" />}
			{words === null && <p className="mt-4 text-[var(--text-secondary)]">The dictionary is not available on this server.</p>}

			{words && (
				<div className="mt-4 space-y-8">
					{words.open > 0 && (
						<Button variant="brand" className="h-12 w-full text-base" asChild>
							<Link to="/words/check"><Play className="h-4 w-4" /> Check words ({words.open})</Link>
						</Button>
					)}

					<form
						className="flex items-center gap-2"
						onSubmit={(e) => {
							e.preventDefault();
							change.mutate({ method: "POST", path: "", body: { text } }, { onSuccess: () => setText("") });
						}}
					>
						<Input className="h-12 min-w-0 flex-1" value={text} maxLength={100} onChange={(e) => setText(e.target.value)} placeholder="Name or term" aria-label="Name or term to add" />
						<Button type="submit" size="lg" className="h-12" variant="brand" disabled={!text.trim() || change.isPending}>Add</Button>
					</form>

					<section>
						<h2 className={headingClass}>Names and terms ({own.length})</h2>
						{own.length > 0
							? <TermList terms={own} onRemove={remove} />
							: <p className="text-sm text-[var(--text-secondary)]">Nothing yet. Add the names of companies, products and people that are often written wrong.</p>}
					</section>

					{words.people.length > 0 && (
						<section>
							<h2 className={headingClass}>People</h2>
							<p className="text-[var(--text-primary)]">{words.people.join(", ")}</p>
							<p className="mt-1 text-sm text-[var(--text-secondary)]">These come from <Link className="underline" to="/voices">Voices</Link>.</p>
						</section>
					)}

					{ignored.length > 0 && (
						<section>
							<h2 className={headingClass}>Ignored ({ignored.length})</h2>
							<p className="mb-3 text-sm text-[var(--text-secondary)]">Scriberr does not ask about these. Remove one to be asked again in new recordings.</p>
							<TermList terms={ignored} onRemove={remove} />
						</section>
					)}
				</div>
			)}
		</MainLayout>
	);
}

function TermList({ terms, onRemove }: { terms: Term[]; onRemove: (term: Term) => void }) {
	return (
		<ul className="flex flex-wrap gap-2">
			{terms.map((term) => (
				<li key={term.id} className="flex max-w-full items-center rounded-full border border-[var(--border-subtle)] bg-[var(--bg-card)] pl-4">
					<span className="truncate text-[var(--text-primary)]">{term.text}</span>
					<Button size="icon" variant="ghost" className="h-11 w-11 shrink-0 rounded-full" aria-label={`Remove ${term.text}`} onClick={() => onRemove(term)}>
						<X className="h-4 w-4" />
					</Button>
				</li>
			))}
		</ul>
	);
}
