import { Play, Square } from "lucide-react";
import { Button } from "@/components/ui/button";
import type { ClipPlayer } from "@/features/voices/hooks/useClipPlayer";

interface PlayButtonProps {
	clip: number | undefined;
	player: ClipPlayer;
	label: string;
	text?: string; // shown instead of the play symbol
	disabled?: boolean;
}

export function PlayButton({ clip, player, label, text, disabled }: PlayButtonProps) {
	const playing = clip !== undefined && player.playing === clip;
	return (
		<Button
			size="icon"
			variant="outline"
			className="h-11 w-11 shrink-0 rounded-full"
			disabled={disabled || clip === undefined}
			onClick={() => clip !== undefined && player.toggle(clip)}
			aria-label={playing ? "Stop" : label}
		>
			{playing ? <Square className="h-4 w-4" /> : text ?? <Play className="h-4 w-4" />}
		</Button>
	);
}
