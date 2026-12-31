import { Link } from "react-router-dom";
import { AudioLines } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useVoices } from "@/features/voices/hooks/useVoices";

/** Says how many voices need an answer. Hidden when there is nothing to do. */
export function VoicesBanner() {
	const { data: voices } = useVoices();
	if (!voices) return null;
	const unnamed = voices.unnamed.length;
	const suggested = voices.unnamed.filter((v) => v.suggestion).length;
	const doubts = voices.doubts.length;
	if (unnamed + doubts === 0) return null;

	const names = unnamed === 1 ? "1 voice needs a name" : `${unnamed} voices need names`;
	const checks = doubts === 1 ? "1 name may be wrong" : `${doubts} names may be wrong`;
	const suggestions = suggested === 1 ? "1 has a suggestion" : `${suggested} have suggestions`;
	const details = [unnamed > 0 && doubts > 0 && checks, suggested > 0 && suggestions].filter(Boolean).join(" · ");

	return (
		<div className="mb-6 flex items-center gap-3 rounded-[var(--radius-card)] border border-[var(--border-subtle)] glass-card p-3 sm:p-4">
			<div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full bg-[var(--brand-light)] text-[var(--brand-solid)]">
				<AudioLines className="h-5 w-5" />
			</div>
			<div className="min-w-0 flex-1">
				<p className="font-semibold text-[var(--text-primary)]">{unnamed > 0 ? names : checks}</p>
				{details && <p className="text-sm text-[var(--text-secondary)]">{details}</p>}
			</div>
			<Button variant="brand" size="lg" asChild>
				<Link to="/voices">{unnamed > 0 ? "Name voices" : "Check"}</Link>
			</Button>
		</div>
	);
}
