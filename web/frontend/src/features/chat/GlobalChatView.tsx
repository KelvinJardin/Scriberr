import { useState } from "react";
import { Header } from "@/components/Header";
import { MainLayout } from "@/components/layout/MainLayout";
import { ChatSessionsSidebar } from "@/components/ChatSessionsSidebar";
import { ChatInterface } from "@/components/ChatInterface";
import { Button } from "@/components/ui/button";
import { ArrowLeft } from "lucide-react";
import { cn } from "@/lib/utils";

/**
 * Full-page AI chat that references every recording (optionally filtered to a
 * recent time window). Reuses the per-recording chat components in "global" mode.
 */
export function GlobalChatView() {
    const [view, setView] = useState<'list' | 'chat'>('list');
    const [activeSessionId, setActiveSessionId] = useState<string | null>(null);

    const handleSessionSelect = (sessionId: string | null) => {
        setActiveSessionId(sessionId);
        setView(sessionId ? 'chat' : 'list');
    };

    return (
        <MainLayout className="min-h-screen bg-[var(--bg-main)]" header={<Header />}>
            <div className="flex flex-col rounded-[var(--radius-card)] border border-[var(--border-subtle)] bg-[var(--bg-card)] shadow-[var(--shadow-float)] overflow-hidden h-[calc(100vh-10rem)]">
                <div className="flex-shrink-0 h-14 border-b border-[var(--border-subtle)] flex items-center gap-2 px-4">
                    {view === 'chat' && (
                        <Button variant="ghost" size="icon" onClick={() => handleSessionSelect(null)} className="h-8 w-8 -ml-2 text-[var(--text-secondary)]">
                            <ArrowLeft className="h-4 w-4" />
                        </Button>
                    )}
                    <span className="font-bold text-[var(--text-primary)]">
                        {view === 'chat' ? 'Chat — all recordings' : 'Chat — all recordings'}
                    </span>
                </div>

                <div className="flex-1 overflow-hidden relative">
                    <div className={cn(
                        "absolute inset-0 transition-transform duration-300 ease-in-out",
                        view === 'list' ? 'translate-x-0' : '-translate-x-full'
                    )}>
                        <ChatSessionsSidebar
                            mode="global"
                            activeSessionId={activeSessionId ?? undefined}
                            onSessionChange={handleSessionSelect}
                        />
                    </div>
                    <div className={cn(
                        "absolute inset-0 transition-transform duration-300 ease-in-out bg-[var(--bg-card)]",
                        view === 'chat' ? 'translate-x-0' : 'translate-x-full'
                    )}>
                        {activeSessionId && (
                            <ChatInterface
                                mode="global"
                                activeSessionId={activeSessionId}
                                onSessionChange={setActiveSessionId}
                                hideSidebar={true}
                            />
                        )}
                    </div>
                </div>
            </div>
        </MainLayout>
    );
}
