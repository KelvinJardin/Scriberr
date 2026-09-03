import { useEffect, useState } from "react";
import { useAuth } from "@/features/auth/hooks/useAuth";
import { useSummaryTemplates } from "@/features/transcription/hooks/useTranscriptionSummary";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { Button } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";

const NO_TEMPLATE = "__none__";

/**
 * Settings for automatically summarizing recordings once transcription finishes.
 */
export function AutoSummarySettings({ disabled = false }: { disabled?: boolean }) {
  const { getAuthHeaders } = useAuth();
  const { data: templates = [] } = useSummaryTemplates();

  const [autoSummarize, setAutoSummarize] = useState(false);
  const [defaultModel, setDefaultModel] = useState("");
  const [templateId, setTemplateId] = useState<string>(NO_TEMPLATE);
  const [models, setModels] = useState<string[]>([]);
  const [saving, setSaving] = useState(false);
  const [saved, setSaved] = useState(false);

  useEffect(() => {
    (async () => {
      try {
        const [sRes, mRes] = await Promise.all([
          fetch("/api/v1/summaries/settings", { headers: getAuthHeaders() }),
          fetch("/api/v1/chat/models", { headers: getAuthHeaders() }),
        ]);
        if (sRes.ok) {
          const s = await sRes.json();
          setAutoSummarize(!!s.auto_summarize);
          setDefaultModel(s.default_model || "");
          setTemplateId(s.default_template_id || NO_TEMPLATE);
        }
        if (mRes.ok) {
          const m = await mRes.json();
          setModels(m.models || []);
        }
      } catch { /* ignore */ }
    })();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  async function save() {
    if (!defaultModel) return;
    setSaving(true);
    setSaved(false);
    try {
      const res = await fetch("/api/v1/summaries/settings", {
        method: "POST",
        headers: { ...getAuthHeaders(), "Content-Type": "application/json" },
        body: JSON.stringify({
          default_model: defaultModel,
          auto_summarize: autoSummarize,
          default_template_id: templateId === NO_TEMPLATE ? "" : templateId,
        }),
      });
      if (res.ok) {
        setSaved(true);
        setTimeout(() => setSaved(false), 2000);
      }
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className="bg-[var(--bg-card)] border border-[var(--border-subtle)] rounded-[var(--radius-card)] p-4 sm:p-6 shadow-sm space-y-4">
      <div>
        <h3 className="text-lg font-medium text-[var(--text-primary)]">Automatic Summaries</h3>
        <p className="text-sm text-[var(--text-secondary)] mt-1">
          Generate a summary automatically whenever a recording finishes transcribing.
        </p>
      </div>

      <label className="flex items-start gap-3 cursor-pointer">
        <Checkbox checked={autoSummarize} onCheckedChange={v => setAutoSummarize(v === true)} disabled={disabled} className="mt-0.5" />
        <span className="text-sm text-[var(--text-secondary)]">Summarize new recordings automatically</span>
      </label>

      <div className="grid gap-4 sm:grid-cols-2">
        <div className="space-y-2">
          <Label className="text-sm text-[var(--text-secondary)]">Model</Label>
          <Select value={defaultModel} onValueChange={setDefaultModel} disabled={disabled}>
            <SelectTrigger className="h-10"><SelectValue placeholder="Select a model" /></SelectTrigger>
            <SelectContent>
              {models.map(m => <SelectItem key={m} value={m}>{m}</SelectItem>)}
            </SelectContent>
          </Select>
        </div>
        <div className="space-y-2">
          <Label className="text-sm text-[var(--text-secondary)]">Template</Label>
          <Select value={templateId} onValueChange={setTemplateId} disabled={disabled}>
            <SelectTrigger className="h-10"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value={NO_TEMPLATE}>Built-in default prompt</SelectItem>
              {templates.map(t => <SelectItem key={t.id} value={t.id}>{t.name}</SelectItem>)}
            </SelectContent>
          </Select>
          <p className="text-xs text-[var(--text-tertiary)]">A template's own model overrides the model above.</p>
        </div>
      </div>

      <div className="flex items-center gap-3">
        <Button onClick={save} disabled={disabled || saving || !defaultModel}>
          {saving ? "Saving…" : "Save"}
        </Button>
        {saved && <span className="text-sm text-[var(--success-solid)]">Saved</span>}
      </div>
    </div>
  );
}
