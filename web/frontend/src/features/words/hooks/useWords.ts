import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useAuth } from "@/features/auth/hooks/useAuth";

export interface Term {
    id: number;
    text: string;
    ignored: boolean;
}

export interface Dictionary {
    terms: Term[];
    people: string[]; // known voices: Scriberr listens for these names too
    open: number; // words to check
}

/** One question: is this word right? */
export interface WordCheck {
    id: number;
    heard: string;
    before: string;
    after: string;
    options: string[]; // what else it can be
    unknown: boolean; // the answer counts for every recording
    count: number;
    recordings: number;
    job_id: string;
    title: string;
    date: string;
}

const queryKey = ["words"];

/** The dictionary. Null when this server has none. */
export function useWords() {
    const { getAuthHeaders } = useAuth();
    return useQuery({
        queryKey,
        queryFn: async (): Promise<Dictionary | null> => {
            const response = await fetch("/api/v1/words", { headers: getAuthHeaders() });
            if (response.status === 404) return null;
            if (!response.ok) throw new Error("Failed to load the dictionary");
            return response.json();
        },
    });
}

/** The words that may be wrong, in all recordings or in one. */
export function useWordChecks(recording = "") {
    const { getAuthHeaders } = useAuth();
    return useQuery({
        queryKey: [...queryKey, "checks", recording],
        queryFn: async (): Promise<WordCheck[]> => {
            const response = await fetch(`/api/v1/words/checks?recording=${encodeURIComponent(recording)}`, { headers: getAuthHeaders() });
            if (response.status === 404) return [];
            if (!response.ok) throw new Error("Failed to load the words");
            return response.json();
        },
    });
}

interface WordChange {
    method: "POST" | "PUT" | "DELETE";
    path: string;
    body?: unknown;
}

/** Every change answers with the new dictionary. */
export function useWordChange() {
    const { getAuthHeaders } = useAuth();
    const queryClient = useQueryClient();
    return useMutation({
        scope: { id: "words" }, // quick answers are saved one after the other
        mutationFn: async ({ method, path, body }: WordChange): Promise<Dictionary> => {
            const response = await fetch(`/api/v1/words${path}`, {
                method,
                headers: { "Content-Type": "application/json", ...getAuthHeaders() },
                body: body ? JSON.stringify(body) : undefined,
            });
            const result = await response.json().catch(() => ({}));
            if (!response.ok) throw new Error(result.error || "Failed to save");
            return result;
        },
        onMutate: () => queryClient.cancelQueries({ queryKey }),
        onSuccess: (words) => {
            queryClient.setQueryData(queryKey, words);
            queryClient.invalidateQueries({ queryKey: [...queryKey, "checks"] });
            queryClient.invalidateQueries({ queryKey: ["transcript"] });
        },
        onError: () => queryClient.invalidateQueries({ queryKey }),
    });
}
