import { useCallback } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useAuth } from "@/features/auth/hooks/useAuth";

export interface Suggestion {
    person_id: number;
    name: string;
    percent: number;
}

export interface UnnamedVoice {
    ids: number[];
    clips: number[]; // examples, the most typical first
    job_id: string;
    title: string;
    speaker: string;
    quote: string;
    seconds: number;
    recordings: number;
    suggestion: Suggestion | null;
}

/** A voice whose name does not fit its sound. */
export interface Doubt {
    id: number;
    clips: number[];
    job_id: string;
    title: string;
    quote: string;
    person_id: number;
    name: string;
    sounds_like: Suggestion;
}

export interface KnownPerson {
    id: number;
    name: string;
    me: boolean;
    confirmed: number;
    recordings: number;
    to_check: number;
}

export interface PersonClip {
    id: number;
    start: number;
    end: number;
    quote: string;
    verdict: "" | "yes" | "no";
    check: boolean;
    sounds_like: string;
    found_in: string; // whose voice it is in now, when this clip is only a guess
    fit: number; // likeness to the person; only good for comparing clips
}

export interface PersonVoice {
    id: number;
    job_id: string;
    title: string;
    speaker: string;
    date: string | null;
    deleted: boolean;
    named: boolean;
    confirmed: boolean;
    match: number;
    sounds_like: Suggestion | null;
    clips: PersonClip[];
    removed: PersonClip[];
}

export interface PersonDetail {
    id: number;
    name: string;
    me: boolean;
    voices: PersonVoice[];
}

export interface Voices {
    unnamed: UnnamedVoice[];
    doubts: Doubt[];
    people: KnownPerson[];
    waiting: number;
    found?: number; // voices that got the name, after looking for a person
}

/** One question: who is this? */
export interface VoiceCheck {
    voice: number; // the answer names this whole voice; 0 when it is about one clip
    clips: number[];
    person: string; // the name it has now
    quote: string;
    job_id: string;
    title: string;
    date: string;
    options: string[]; // the most likely first
    unknown: boolean; // "I don't know" is a possible answer
}

/** One speaker of a recording. */
export interface RecordingVoice {
    id: number;
    speaker: string;
    person_id: number;
    name: string;
    named: boolean; // false: the name is only a suggestion
    certainty: "known" | "unsure" | "unknown";
    confirmed: boolean;
    match: number;
    clips: number[];
    unheard: number; // clips without an answer
}

export interface RecordingSpeakers {
    job_id: string;
    read: boolean; // false: the voices are still being read
    to_check: number;
    me: string;
    voices: RecordingVoice[];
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

/** Everything Scriberr is not sure of, in all recordings or in one. */
export function useVoiceChecks(recording = "") {
    const { getAuthHeaders } = useAuth();
    return useQuery({
        queryKey: [...queryKey, "checks", recording],
        queryFn: async (): Promise<VoiceCheck[]> => {
            const response = await fetch(`/api/v1/voices/checks?recording=${encodeURIComponent(recording)}`, { headers: getAuthHeaders() });
            if (response.status === 404) return []; // voice learning is off
            if (!response.ok) throw new Error("Failed to load the checks");
            return response.json();
        },
    });
}

/** Who speaks in one recording. Null while there is nothing to tell. */
export function useRecordingVoices(jobId: string) {
    const { getAuthHeaders } = useAuth();
    return useQuery({
        queryKey: [...queryKey, "recording", jobId],
        queryFn: async (): Promise<RecordingSpeakers | null> => {
            const response = await fetch(`/api/v1/voices/recordings/${encodeURIComponent(jobId)}`, { headers: getAuthHeaders() });
            if (response.status === 404) return null;
            if (!response.ok) throw new Error("Failed to load the voices");
            return response.json();
        },
        refetchInterval: (query) => (query.state.data?.read === false ? 15_000 : false),
    });
}

export interface Score {
    name: string;
    right: number;
    unsure: number;
    wrong: number;
    untested: number; // not heard enough in other recordings
}

/** A voice that did not get its own name in the test. */
export interface TestVoice {
    kind: "wrong" | "stranger" | "unsure";
    job_id: string;
    title: string;
    date: string;
    name: string;
    like: string;
    match: number;
    seconds: number;
    clips: number[];
}

export interface Accuracy {
    total: Score;
    lowest_own: number;
    highest_other: number;
    strangers: number;
    strangers_named: number;
    people: Score[];
    devices: Score[];
    problems: TestVoice[];
}

/** Names every confirmed voice again, without what its own recording taught. */
export function useAccuracy() {
    const { getAuthHeaders } = useAuth();
    return useQuery({
        queryKey: [...queryKey, "accuracy"],
        queryFn: async (): Promise<Accuracy> => {
            const response = await fetch("/api/v1/voices/accuracy", { headers: getAuthHeaders() });
            if (!response.ok) throw new Error("Failed to test the voices");
            return response.json();
        },
    });
}

/** All clips of one person. The data is null when the person does not exist. */
export function usePerson(id: number) {
    const { getAuthHeaders } = useAuth();
    return useQuery({
        queryKey: [...queryKey, "person", id],
        queryFn: async (): Promise<PersonDetail | null> => {
            const response = await fetch(`/api/v1/voices/people/${id}`, { headers: getAuthHeaders() });
            if (response.status === 404 || response.status === 400) return null;
            if (!response.ok) throw new Error("Failed to load this person");
            return response.json();
        },
    });
}

export interface ClipAnswer {
    clip: number;
    verdict: "" | "yes" | "no";
    person_id?: number;
    name?: string;
}

/** Answers for one clip on the page of a person. The page changes at once. */
export function useClipAnswer(person: number) {
    const { getAuthHeaders } = useAuth();
    const queryClient = useQueryClient();
    const personKey = [...queryKey, "person", person];
    return useMutation({
        scope: { id: "voices" }, // quick answers are saved one after the other
        mutationFn: async ({ clip, ...body }: ClipAnswer) => {
            const response = await fetch(`/api/v1/voices/clip/${clip}`, {
                method: "PUT",
                headers: { "Content-Type": "application/json", ...getAuthHeaders() },
                body: JSON.stringify(body),
            });
            if (!response.ok) throw new Error((await response.json().catch(() => ({}))).error || "Failed to save");
        },
        onMutate: async ({ clip, verdict, person_id }) => {
            await queryClient.cancelQueries({ queryKey });
            queryClient.setQueryData<PersonDetail | null>(personKey, (old) => old && {
                ...old,
                voices: old.voices.map((voice) => {
                    const target = [...voice.clips, ...voice.removed].find((c) => c.id === clip);
                    if (!target) return voice;
                    const changed = { ...target, verdict, check: false };
                    const stays = person_id === person && verdict === "yes" || verdict === "";
                    const removed = person_id === person && verdict === "no";
                    return {
                        ...voice,
                        clips: stays
                            ? [...voice.clips.filter((c) => c.id !== clip), changed].sort((a, b) => a.start - b.start)
                            : voice.clips.filter((c) => c.id !== clip),
                        removed: [...voice.removed.filter((c) => c.id !== clip), ...(removed ? [changed] : [])],
                    };
                }),
            });
        },
        onSettled: () => {
            // Wait for the last answer: an earlier result would undo the later ones on screen.
            if (queryClient.isMutating({ mutationKey: ["clip-answer"] }) === 1) {
                queryClient.invalidateQueries({ queryKey });
                queryClient.invalidateQueries({ queryKey: ["speakerMappings"] });
                queryClient.invalidateQueries({ queryKey: ["transcript"] });
            }
        },
        mutationKey: ["clip-answer"],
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
        scope: { id: "voices" },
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
            queryClient.invalidateQueries({ queryKey: [...queryKey, "person"] });
            queryClient.invalidateQueries({ queryKey: [...queryKey, "checks"] });
            queryClient.invalidateQueries({ queryKey: [...queryKey, "recording"] });
            queryClient.invalidateQueries({ queryKey: [...queryKey, "accuracy"] });
            queryClient.invalidateQueries({ queryKey: ["speakerMappings"] });
            queryClient.invalidateQueries({ queryKey: ["transcript"] });
            queryClient.invalidateQueries({ queryKey: ["words"] }); // names are words too
        },
        onError: () => queryClient.invalidateQueries({ queryKey }),
    });
}

export type ClipSource = "voices" | "words";

/** Returns a function that fetches a clip as a playable URL. */
export function useClip(source: ClipSource) {
    const { getAuthHeaders } = useAuth();
    return useCallback(async (id: number) => {
        const response = await fetch(`/api/v1/${source}/clip/${id}`, { headers: getAuthHeaders() });
        if (!response.ok) throw new Error("The audio of this recording cannot be played");
        return URL.createObjectURL(await response.blob());
    }, [getAuthHeaders, source]);
}
