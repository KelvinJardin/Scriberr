import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useAuth } from "@/features/auth/hooks/useAuth";
import type { AudioFile } from "@/features/transcription/hooks/useAudioDetail";

const devices = { glasses: "Glasses", phone: "Phone", "work-pc": "Work PC", unknown: "Unknown device" };
const settings = { "teams-call": "Teams call", "phone-call": "Phone call", "in-person": "In person", unknown: "Unknown setting" };

type Origin = Pick<AudioFile, "device" | "setting">;

/** Where the recording was made. The user can correct it. */
export function RecordingOrigin({ file }: { file: AudioFile }) {
	const { getAuthHeaders } = useAuth();
	const queryClient = useQueryClient();
	const queryKey = ["audio", file.id];
	const change = useMutation({
		mutationFn: async (origin: Origin) => {
			const response = await fetch(`/api/v1/transcription/${file.id}/origin`, {
				method: "PUT",
				headers: { "Content-Type": "application/json", ...getAuthHeaders() },
				body: JSON.stringify(origin),
			});
			if (!response.ok) throw new Error("Failed to save");
		},
		onMutate: (origin) => queryClient.setQueryData<AudioFile>(queryKey, (old) => old && { ...old, ...origin }),
		onSettled: () => queryClient.invalidateQueries({ queryKey }),
	});
	return (
		<span className="flex items-center gap-2">
			<Choice label="Device" value={file.device} options={devices} onChange={(device) => change.mutate({ device })} />
			<Choice label="Setting" value={file.setting} options={settings} onChange={(setting) => change.mutate({ setting })} />
			{change.error && <span role="alert" className="normal-case text-[var(--error)]">{change.error.message}</span>}
		</span>
	);
}

interface ChoiceProps {
	label: string;
	value?: string;
	options: Record<string, string>;
	onChange: (value: string) => void;
}

function Choice({ label, value, options, onChange }: ChoiceProps) {
	return (
		<select
			className="h-9 max-w-32 sm:max-w-40 cursor-pointer rounded-[var(--radius-btn)] border border-[var(--border-subtle)] bg-[var(--bg-card)] px-2 text-xs font-medium normal-case tracking-normal text-[var(--text-primary)]"
			aria-label={label}
			value={value || "unknown"}
			onChange={(e) => onChange(e.target.value)}
		>
			{Object.entries(options).map(([key, text]) => <option key={key} value={key}>{text}</option>)}
		</select>
	);
}
