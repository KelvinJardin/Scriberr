import { useCallback } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useAuth } from "@/features/auth/hooks/useAuth";

export interface UnnamedVoice {
    ids: number[]; // the first is the one that is played
    job_id: string;
    title: string;
    speaker: string;
    quote: string;
    seconds: number;
    recordings: number;
    suggestion: { person_id: number; name: string; percent: number } | null;
}

export interface KnownPerson {
    id: number;
    name: string;
    confirmed: number;
    recordings: number;
}

export interface Voices {
    unnamed: UnnamedVoice[];
    people: KnownPerson[];
    waiting: number;
}

const queryKey = ["voices"];

export function useVoices() {
    const { getAuthHeaders } = useAuth();
    return useQuery({
        queryKey,
        queryFn: async (): Promise<Voices | null> => {
            const response = await fetch("/api/v1/voices", { headers: getAuthHeaders() });
            if (response.status === 404) return null; // voice learning is off
            if (!response.ok) throw new Error("Failed to load voices");
            return response.json();
        },
        // Voices are read in the background: look more often while that goes on.
        refetchInterval: (query) => (query.state.data?.waiting ? 15_000 : 60_000),
    });
}

interface VoiceChange {
    method: "POST" | "PUT" | "DELETE";
    path: string;
    body?: unknown;
}

/** Every change answers with the new list, because one name can settle many voices. */
export function useVoiceChange() {
    const { getAuthHeaders } = useAuth();
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ method, path, body }: VoiceChange): Promise<Voices> => {
            const response = await fetch(`/api/v1/voices/${path}`, {
                method,
                headers: { "Content-Type": "application/json", ...getAuthHeaders() },
                body: body ? JSON.stringify(body) : undefined,
            });
            const result = await response.json().catch(() => ({}));
            if (!response.ok) throw new Error(result.error || "Failed to save");
            return result;
        },
        onMutate: () => queryClient.cancelQueries({ queryKey }),
        onSuccess: (voices) => {
            queryClient.setQueryData(queryKey, voices);
            queryClient.invalidateQueries({ queryKey: ["speakerMappings"] });
        },
        onError: () => queryClient.invalidateQueries({ queryKey }),
    });
}

/** Returns a function that fetches a short clip of a voice as a playable URL. */
export function useVoiceClip() {
    const { getAuthHeaders } = useAuth();
    return useCallback(async (id: number) => {
        const response = await fetch(`/api/v1/voices/clip/${id}`, { headers: getAuthHeaders() });
        if (!response.ok) throw new Error("The audio of this recording cannot be played");
        return URL.createObjectURL(await response.blob());
    }, [getAuthHeaders]);
}
