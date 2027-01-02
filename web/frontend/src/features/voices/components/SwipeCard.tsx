import type { ReactNode, Ref } from "react";
import { motion, useMotionValue, useTransform } from "framer-motion";
import type { Verdict } from "@/features/voices/hooks/useArrowKeys";

const SWIPE = 90; // pixels that count as an answer

const card = {
	shown: { x: 0, opacity: 1, scale: 1 },
	next: { x: 0, opacity: 0, scale: 0.95 },
	gone: (verdict?: Verdict) => ({ x: verdict === "no" ? -400 : 400, opacity: 0 }),
};

interface SwipeCardProps {
	yes: string; // what a swipe to the right says
	no: string;
	onSwipe: (verdict: Verdict) => void;
	children: ReactNode;
	ref?: Ref<HTMLDivElement>;
}

/** A card that flies away to the right for yes and to the left for no. */
export function SwipeCard({ yes, no, onSwipe, children, ref }: SwipeCardProps) {
	const x = useMotionValue(0);
	const rotate = useTransform(x, [-200, 200], [-8, 8]);
	const yesOpacity = useTransform(x, [20, SWIPE], [0, 1]);
	const noOpacity = useTransform(x, [-SWIPE, -20], [1, 0]);
	const badge = "pointer-events-none absolute top-4 rounded-[var(--radius-btn)] border-2 bg-[var(--bg-card)] px-3 py-1 font-bold";
	return (
		<motion.div
			ref={ref}
			className="relative w-full cursor-grab touch-pan-y select-none active:cursor-grabbing"
			style={{ x, rotate }}
			variants={card}
			initial="next"
			animate="shown"
			exit="gone"
			transition={{ duration: 0.2 }}
			drag="x"
			dragSnapToOrigin
			dragMomentum={false}
			onDragEnd={(_, { offset, velocity }) => {
				const flick = Math.abs(velocity.x) > 500 && Math.abs(offset.x) > 30 && Math.sign(velocity.x) === Math.sign(offset.x);
				if (Math.abs(offset.x) > SWIPE || flick) onSwipe(offset.x > 0 ? "yes" : "no");
			}}
		>
			{children}
			<motion.span style={{ opacity: yesOpacity }} className={`${badge} left-4 border-[var(--success)] text-[var(--success)]`} aria-hidden>{yes}</motion.span>
			<motion.span style={{ opacity: noOpacity }} className={`${badge} right-4 border-[var(--error)] text-[var(--error)]`} aria-hidden>{no}</motion.span>
		</motion.div>
	);
}
