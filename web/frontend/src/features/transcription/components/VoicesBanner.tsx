import { useState } from "react";
import { AudioLines } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useVoices } from "@/features/transcription/hooks/useVoices";
import { VoicesDialog } from "./VoicesDialog";

/** Says how many voices need a name. Hidden when there is nothing to do. */
export function VoicesBanner() {
	const { data: voices } = useVoices();
	const [open, setOpen] = useState(false);
	const total = voices?.unnamed.length ?? 0;
	const suggested = voices?.unnamed.filter((v) => v.suggestion).length ?? 0;

	return (
		<>
			{total > 0 && (
				<div className="mb-6 flex items-center gap-3 rounded-[var(--radius-card)] border border-[var(--border-subtle)] glass-card p-3 sm:p-4">
					<div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full bg-[var(--brand-light)] text-[var(--brand-solid)]">
						<AudioLines className="h-5 w-5" />
					</div>
					<div className="min-w-0 flex-1">
						<p className="font-semibold text-[var(--text-primary)]">
							{total === 1 ? "1 voice needs a name" : `${total} voices need names`}
						</p>
						{suggested > 0 && (
							<p className="text-sm text-[var(--text-secondary)]">
								{suggested === 1 ? "1 has a suggestion" : `${suggested} have suggestions`}
							</p>
						)}
					</div>
					<Button variant="brand" onClick={() => setOpen(true)}>Name voices</Button>
				</div>
			)}
			{/* Outside the banner, so that it stays open when the last voice gets a name. */}
			<VoicesDialog open={open} onOpenChange={setOpen} />
		</>
	);
}
