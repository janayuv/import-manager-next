import { Mail } from 'lucide-react';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';

export function GmailAgentPage() {
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Mail className="h-5 w-5 text-primary" />
          Email AI Inbox
        </CardTitle>
        <CardDescription>
          Verify &amp; Approve queue for Gmail logistics emails and extracted shipment proposals.
        </CardDescription>
      </CardHeader>
      <CardContent className="text-sm text-muted-foreground">
        Loading Gmail AI Agent Verify &amp; Approve workspace...
      </CardContent>
    </Card>
  );
}
