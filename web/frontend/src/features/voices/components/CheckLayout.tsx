import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { ArrowLeft, Play, Square, Undo2 } from "lucide-react";
import { Header } from "@/components/Header";
import { MainLayout } from "@/components/layout/MainLayout";
import { Button } from "@/components/ui/button";
import type { ClipPlayer } from "@/features/voices/hooks/useClipPlayer";

interface CheckLayoutProps {
	back: string;
	title: string;
	left: number;
	error?: string;
	onUndo?: () => void; // absent when there is nothing to take back
	children: ReactNode;
}

/** The frame of a page that asks one question at a time. */
export function CheckLayout({ back, title, left, error, onUndo, children }: CheckLayoutProps) {
	return (
		<MainLayout header={<Header />}>
			<div className="-mx-4 overflow-x-clip px-4 sm:mx-auto sm:max-w-md">
				<div className="flex items-center gap-2">
					<Button size="icon" variant="ghost" className="h-11 w-11" asChild>
						<Link to={back} aria-label="Back"><ArrowLeft className="h-5 w-5" /></Link>
					</Button>
					<div className="min-w-0 flex-1">
						<h1 className="truncate font-display text-xl font-bold text-[var(--text-primary)]">{title}</h1>
						<p className="text-xs text-[var(--text-secondary)]" aria-live="polite">{left} left</p>
					</div>
					<Button size="lg" variant="outline" disabled={!onUndo} onClick={onUndo}><Undo2 className="h-4 w-4" /> Undo</Button>
				</div>
				{error && <p role="alert" className="py-2 text-sm text-[var(--error)]">{error}</p>}
				<div className="mt-4">{children}</div>
			</div>
		</MainLayout>
	);
}

interface ClipFaceProps {
	clip: number;
	quote: ReactNode;
	title: string;
	about: string;
	player: ClipPlayer;
}

/** What is asked about: a large play button, the words and where they come from. */
export function ClipFace({ clip, quote, title, about, player }: ClipFaceProps) {
	const playing = player.playing === clip;
	return (
		<div className="flex min-h-64 flex-col items-center justify-center gap-4 rounded-[var(--radius-card)] border border-[var(--border-subtle)] bg-[var(--bg-card)] p-5 text-center">
			<Button
				size="icon"
				variant={playing ? "brand" : "outline"}
				className="h-20 w-20 rounded-full"
				aria-label={playing ? "Stop" : "Play again"}
				onClick={() => player.toggle(clip)}
			>
				{playing ? <Square className="size-7" /> : <Play className="size-7" />}
			</Button>
			<p className="line-clamp-4 text-lg text-[var(--text-primary)]">{quote ? <>“{quote}”</> : "No words"}</p>
			<div className="w-full text-xs text-[var(--text-secondary)]">
				<p className="truncate">{title}</p>
				{about && <p className="font-medium text-[var(--text-primary)]">{about}</p>}
			</div>
		</div>
	);
}
