import { Link } from "react-router-dom";
import { BookA } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useWordChecks } from "@/features/words/hooks/useWords";

/** Leads to the words of one recording that may be wrong. Hidden when there are none. */
export function WordChecksLink({ jobId }: { jobId: string }) {
	const { data: checks } = useWordChecks(jobId);
	if (!checks || checks.length === 0) return null;
	return (
		<Button variant="outline" className="h-12 w-full text-base" asChild>
			<Link to={`/words/check?recording=${jobId}`}><BookA className="h-4 w-4" /> Check words ({checks.length})</Link>
		</Button>
	);
}
