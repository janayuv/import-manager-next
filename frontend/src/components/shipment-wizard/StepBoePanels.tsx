import * as React from 'react';
import { Link } from 'react-router-dom';
import {
  Calculator,
  ExternalLink,
  FileCheck2,
  FileSpreadsheet,
  IndianRupee,
  Link2Off,
  Save,
  Ship,
  Truck,
  Upload,
} from 'lucide-react';
import { toast } from 'sonner';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { NativeSelect } from '@/components/ui/native-select';
import { Textarea } from '@/components/ui/textarea';
import {
  shipmentWizardService,
  type BOEAttachment,
  type ShipmentWizardState,
} from '@/services/shipment-wizard-service';

function readFileAsBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      const result = reader.result;
      if (typeof result !== 'string') {
        reject(new Error('Unable to read file contents'));
        return;
      }
      const commaIdx = result.indexOf(',');
      resolve(commaIdx >= 0 ? result.slice(commaIdx + 1) : result);
    };
    reader.onerror = () => reject(reader.error ?? new Error('Failed to read file'));
    reader.readAsDataURL(file);
  });
}

function formatInr(amount: number): string {
  return `INR ${Number(amount || 0).toLocaleString('en-IN', {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  })}`;
}

function AttachmentList({
  attachments,
  category,
}: {
  attachments: BOEAttachment[];
  category: string;
}) {
  const filtered = attachments.filter(
    (a) => (a.docCategory || 'OTHER').toUpperCase() === category.toUpperCase(),
  );
  if (filtered.length === 0) {
    return <p className="text-[11px] text-muted-foreground">No {category.toLowerCase().replace('_', ' ')} files uploaded yet.</p>;
  }
  return (
    <ul className="space-y-1 text-xs">
      {filtered.map((att) => (
        <li
          key={att.id}
          className="flex items-center justify-between rounded border border-border bg-muted/20 px-2.5 py-1"
        >
          <span className="truncate font-mono">{att.fileName}</span>
          <span className="shrink-0 text-[10px] text-muted-foreground">{att.uploadedAt}</span>
        </li>
      ))}
    </ul>
  );
}

export interface StepBoePanelProps {
  state: ShipmentWizardState;
  canWrite: boolean;
  onStateUpdated: (next: ShipmentWizardState) => void;
  onRefreshState: () => Promise<void>;
}

/**
 * Milestone 3 panel: BOE First Copy (strictly BE Number, BE Date, optional Port/CHA, First Copy upload,
 * 1:1 Unlink BOE) plus separate Customs Duty Payment & Challan card.
 * Exchange rate, freight, EXW, interest, and item-wise duty calculation belong strictly to Milestone 4.
 */
export function StepBoeFirstCopyPanel({
  state,
  canWrite,
  onStateUpdated,
  onRefreshState,
}: StepBoePanelProps) {
  const [beNumber, setBeNumber] = React.useState('');
  const [beDate, setBeDate] = React.useState('');
  const [location, setLocation] = React.useState('INMAA4');
  const [chaName, setChaName] = React.useState('');
  const [firstCopyDate, setFirstCopyDate] = React.useState('');
  const [savingBoe, setSavingBoe] = React.useState(false);
  const [unlinking, setUnlinking] = React.useState(false);

  const [paymentDate, setPaymentDate] = React.useState('');
  const [dutyPaid, setDutyPaid] = React.useState('0');
  const [challanNumber, setChallanNumber] = React.useState('');
  const [refId, setRefId] = React.useState('');
  const [transactionId, setTransactionId] = React.useState('');
  const [savingDuty, setSavingDuty] = React.useState(false);

  const [uploadingCategory, setUploadingCategory] = React.useState<string | null>(null);
  const prevFirstCopySyncKeyRef = React.useRef<string | null>(null);
  const prevDutySyncKeyRef = React.useRef<string | null>(null);

  React.useEffect(() => {
    const firstCopySyncKey = [
      state.shipment.id,
      state.boe?.boeId ?? '',
      state.boe?.beNumber ?? '',
      state.boe?.beDate ?? '',
      state.boe?.location ?? '',
      state.shipment.chaName ?? '',
      state.boe?.firstCopyDate ?? '',
    ].join('|');
    if (prevFirstCopySyncKeyRef.current !== firstCopySyncKey) {
      prevFirstCopySyncKeyRef.current = firstCopySyncKey;
      setBeNumber(state.boe?.beNumber || '');
      setBeDate(state.boe?.beDate || '');
      setLocation(state.boe?.location || 'INMAA4');
      setChaName(state.shipment.chaName || '');
      setFirstCopyDate(state.boe?.firstCopyDate || '');
    }

    const dutySyncKey = [
      state.shipment.id,
      state.boe?.boeId ?? '',
      state.boe?.paymentDate ?? '',
      state.boe?.dutyPaid ?? 0,
      state.boe?.challanNumber ?? '',
      state.boe?.refId ?? '',
      state.boe?.transactionId ?? '',
    ].join('|');
    if (prevDutySyncKeyRef.current !== dutySyncKey) {
      prevDutySyncKeyRef.current = dutySyncKey;
      setPaymentDate(state.boe?.paymentDate || '');
      setDutyPaid(String(state.boe?.dutyPaid ?? 0));
      setChallanNumber(state.boe?.challanNumber || '');
      setRefId(state.boe?.refId || '');
      setTransactionId(state.boe?.transactionId || '');
    }
  }, [state]);

  const linkedBoeId = state.boe?.boeId || state.shipment.boeId || '';
  const hasLinkedBoe = Boolean(linkedBoeId);
  const isReadOnly = !canWrite || state.shipment.isFrozen;

  const handleSaveFirstCopy = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!beNumber.trim()) {
      toast.error('BE Number is required.');
      return;
    }
    if (!beDate.trim()) {
      toast.error('BE Date is required.');
      return;
    }
    setSavingBoe(true);
    try {
      const updated = await shipmentWizardService.saveStepBOEFirstCopy({
        shipmentId: state.shipment.id,
        boeId: linkedBoeId || undefined,
        beNumber: beNumber.trim(),
        beDate: beDate.trim(),
        location: location.trim() || 'INMAA4',
        chaName: chaName.trim(),
        firstCopyDate: firstCopyDate.trim(),
      });
      toast.success('Saved BOE First Copy (1:1 linked)');
      onStateUpdated(updated);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingBoe(false);
    }
  };

  const handleUnlinkBoe = async () => {
    setUnlinking(true);
    try {
      const updated = await shipmentWizardService.unlinkBOE(state.shipment.id);
      toast.success('Unlinked BOE from shipment');
      onStateUpdated(updated);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setUnlinking(false);
    }
  };

  const handleSaveDutyPayment = async (e: React.FormEvent) => {
    e.preventDefault();
    const amount = Number.parseFloat(dutyPaid) || 0;
    if (amount < 0) {
      toast.error('Duty paid cannot be negative.');
      return;
    }
    setSavingDuty(true);
    try {
      const updated = await shipmentWizardService.saveStepDutyPayment({
        shipmentId: state.shipment.id,
        boeId: linkedBoeId || undefined,
        paymentDate: paymentDate.trim(),
        dutyPaid: amount,
        challanNumber: challanNumber.trim(),
        refId: refId.trim(),
        transactionId: transactionId.trim(),
      });
      toast.success('Saved customs duty payment details');
      onStateUpdated(updated);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingDuty(false);
    }
  };

  const handleUpload = async (
    category: 'FIRST_COPY' | 'CHALLAN',
    e: React.ChangeEvent<HTMLInputElement>,
  ) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setUploadingCategory(category);
    try {
      const base64 = await readFileAsBase64(file);
      await shipmentWizardService.uploadBOEStageAttachment(
        state.shipment.id,
        category,
        file.name,
        base64,
      );
      toast.success(`Uploaded ${file.name}`);
      await onRefreshState();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setUploadingCategory(null);
    }
  };

  return (
    <div className="grid grid-cols-1 gap-4 lg:grid-cols-2" data-step-slot="boe_first_copy">
      <Card>
        <CardHeader className="pb-3">
          <div className="flex flex-wrap items-start justify-between gap-2">
            <div>
              <CardTitle className="flex items-center gap-2 text-base">
                <FileSpreadsheet className="h-4 w-4 text-primary" />
                1:1 Bill of Entry — First Copy
              </CardTitle>
              <CardDescription>
                Captures only BE Number &amp; BE Date (plus optional Port/CHA). Exchange rate and item duty calculation happen at Step 4.
              </CardDescription>
            </div>
            {hasLinkedBoe && !isReadOnly && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={unlinking}
                onClick={() => void handleUnlinkBoe()}
              >
                <Link2Off className="h-3.5 w-3.5" />
                <span>{unlinking ? 'Unlinking...' : 'Unlink BOE'}</span>
              </Button>
            )}
          </div>
        </CardHeader>
        <CardContent className="space-y-4">
          <form onSubmit={(e) => void handleSaveFirstCopy(e)} className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="space-y-1">
              <Label htmlFor="wiz-boe-beNumber">BE Number *</Label>
              <Input
                id="wiz-boe-beNumber"
                value={beNumber}
                disabled={isReadOnly || savingBoe}
                onChange={(e) => setBeNumber(e.target.value)}
                placeholder="e.g. 7788990"
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor="wiz-boe-beDate">BE Date *</Label>
              <Input
                id="wiz-boe-beDate"
                type="date"
                value={beDate}
                disabled={isReadOnly || savingBoe}
                onChange={(e) => setBeDate(e.target.value)}
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor="wiz-boe-location">Port Location</Label>
              <Input
                id="wiz-boe-location"
                value={location}
                disabled={isReadOnly || savingBoe}
                onChange={(e) => setLocation(e.target.value)}
                placeholder="INMAA4"
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor="wiz-boe-chaName">CHA Name</Label>
              <Input
                id="wiz-boe-chaName"
                value={chaName}
                disabled={isReadOnly || savingBoe}
                onChange={(e) => setChaName(e.target.value)}
                placeholder="Clearing House Agent"
              />
            </div>

            <div className="space-y-1 sm:col-span-2">
              <Label htmlFor="wiz-boe-firstCopyDate">First Copy Date</Label>
              <Input
                id="wiz-boe-firstCopyDate"
                type="date"
                value={firstCopyDate}
                disabled={isReadOnly || savingBoe}
                onChange={(e) => setFirstCopyDate(e.target.value)}
              />
            </div>

            <div className="flex justify-end sm:col-span-2">
              <Button type="submit" size="sm" disabled={isReadOnly || savingBoe}>
                <Save className="h-3.5 w-3.5" />
                <span>{savingBoe ? 'Saving...' : 'Save BOE First Copy'}</span>
              </Button>
            </div>
          </form>

          <div className="space-y-2 border-t border-border pt-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <Label htmlFor="wiz-boe-first-upload" className="flex items-center gap-1.5 text-xs font-medium">
                <Upload className="h-3.5 w-3.5 text-muted-foreground" />
                Upload First Copy
              </Label>
              {state.boe?.boeStage && (
                <Badge variant="outline" className="text-[10px]">
                  Stage: {state.boe.boeStage}
                </Badge>
              )}
            </div>
            <Input
              id="wiz-boe-first-upload"
              type="file"
              disabled={!hasLinkedBoe || isReadOnly || uploadingCategory !== null}
              onChange={(e) => void handleUpload('FIRST_COPY', e)}
              className="text-xs"
            />
            {!hasLinkedBoe && (
              <p className="text-[11px] text-muted-foreground">
                Save BE Number &amp; BE Date first to enable First Copy file upload.
              </p>
            )}
            <AttachmentList attachments={state.boeAttachments} category="FIRST_COPY" />
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="pb-3">
          <CardTitle className="flex items-center gap-2 text-base">
            <IndianRupee className="h-4 w-4 text-primary" />
            Customs Duty Payment &amp; Challan
          </CardTitle>
          <CardDescription>
            Record ICEGATE customs duty payment on the 1:1 linked Bill of Entry.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <form onSubmit={(e) => void handleSaveDutyPayment(e)} className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="space-y-1">
              <Label htmlFor="wiz-duty-paymentDate">Payment Date</Label>
              <Input
                id="wiz-duty-paymentDate"
                type="date"
                value={paymentDate}
                disabled={!hasLinkedBoe || isReadOnly || savingDuty}
                onChange={(e) => setPaymentDate(e.target.value)}
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor="wiz-duty-dutyPaid">Duty Paid (INR)</Label>
              <Input
                id="wiz-duty-dutyPaid"
                type="number"
                min="0"
                step="0.01"
                value={dutyPaid}
                disabled={!hasLinkedBoe || isReadOnly || savingDuty}
                onChange={(e) => setDutyPaid(e.target.value)}
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor="wiz-duty-challanNumber">Challan Number</Label>
              <Input
                id="wiz-duty-challanNumber"
                value={challanNumber}
                disabled={!hasLinkedBoe || isReadOnly || savingDuty}
                onChange={(e) => setChallanNumber(e.target.value)}
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor="wiz-duty-refId">Ref ID</Label>
              <Input
                id="wiz-duty-refId"
                value={refId}
                disabled={!hasLinkedBoe || isReadOnly || savingDuty}
                onChange={(e) => setRefId(e.target.value)}
              />
            </div>

            <div className="space-y-1 sm:col-span-2">
              <Label htmlFor="wiz-duty-transactionId">Transaction ID</Label>
              <Input
                id="wiz-duty-transactionId"
                value={transactionId}
                disabled={!hasLinkedBoe || isReadOnly || savingDuty}
                onChange={(e) => setTransactionId(e.target.value)}
              />
            </div>

            <div className="flex justify-end sm:col-span-2">
              <Button type="submit" size="sm" disabled={!hasLinkedBoe || isReadOnly || savingDuty}>
                <Save className="h-3.5 w-3.5" />
                <span>{savingDuty ? 'Saving...' : 'Save Duty Payment'}</span>
              </Button>
            </div>
          </form>

          <div className="space-y-2 border-t border-border pt-3">
            <Label htmlFor="wiz-boe-challan-upload" className="flex items-center gap-1.5 text-xs font-medium">
              <Upload className="h-3.5 w-3.5 text-muted-foreground" />
              Upload Challan
            </Label>
            <Input
              id="wiz-boe-challan-upload"
              type="file"
              disabled={!hasLinkedBoe || isReadOnly || uploadingCategory !== null}
              onChange={(e) => void handleUpload('CHALLAN', e)}
              className="text-xs"
            />
            <AttachmentList attachments={state.boeAttachments} category="CHALLAN" />
          </div>
        </CardContent>
      </Card>
    </div>
  );
}

/**
 * Milestone 4 panel: Final BOE Copy & OOC Date, BOE Duty Calculation summary + deep-link to BOE Entry,
 * Freight & Liner operational charges, and Delivery Order (DO) release tracking.
 */
export function StepBoeFinalCopyPanel({
  state,
  canWrite,
  onStateUpdated,
  onRefreshState,
}: StepBoePanelProps) {
  const [finalCopyDate, setFinalCopyDate] = React.useState('');
  const [oocDate, setOocDate] = React.useState('');
  const [savingFinal, setSavingFinal] = React.useState(false);

  const [flStatus, setFlStatus] = React.useState('PENDING');
  const [flPaidDate, setFlPaidDate] = React.useState('');
  const [flNotes, setFlNotes] = React.useState('');
  const [savingFl, setSavingFl] = React.useState(false);

  const [doStatus, setDoStatus] = React.useState('PENDING');
  const [doNumber, setDoNumber] = React.useState('');
  const [doReleaseDate, setDoReleaseDate] = React.useState('');
  const [savingDo, setSavingDo] = React.useState(false);

  const [uploadingFinal, setUploadingFinal] = React.useState(false);
  const prevFinalCopySyncKeyRef = React.useRef<string | null>(null);
  const prevFreightSyncKeyRef = React.useRef<string | null>(null);
  const prevDoSyncKeyRef = React.useRef<string | null>(null);

  React.useEffect(() => {
    const finalCopySyncKey = [
      state.shipment.id,
      state.boe?.boeId ?? '',
      state.boe?.finalCopyDate ?? '',
      state.boe?.oocDate ?? '',
      state.shipment.customsOocDate ?? '',
    ].join('|');
    if (prevFinalCopySyncKeyRef.current !== finalCopySyncKey) {
      prevFinalCopySyncKeyRef.current = finalCopySyncKey;
      setFinalCopyDate(state.boe?.finalCopyDate || '');
      setOocDate(state.boe?.oocDate || state.shipment.customsOocDate || '');
    }

    const freightSyncKey = [
      state.shipment.id,
      state.shipment.freightLinerChargeStatus ?? '',
      state.shipment.freightLinerPaidDate ?? '',
      state.shipment.freightLinerNotes ?? '',
    ].join('|');
    if (prevFreightSyncKeyRef.current !== freightSyncKey) {
      prevFreightSyncKeyRef.current = freightSyncKey;
      setFlStatus(state.shipment.freightLinerChargeStatus || 'PENDING');
      setFlPaidDate(state.shipment.freightLinerPaidDate || '');
      setFlNotes(state.shipment.freightLinerNotes || '');
    }

    const doSyncKey = [
      state.shipment.id,
      state.shipment.doStatus ?? '',
      state.shipment.doNumber ?? '',
      state.shipment.doReleaseDate ?? '',
    ].join('|');
    if (prevDoSyncKeyRef.current !== doSyncKey) {
      prevDoSyncKeyRef.current = doSyncKey;
      setDoStatus(state.shipment.doStatus || 'PENDING');
      setDoNumber(state.shipment.doNumber || '');
      setDoReleaseDate(state.shipment.doReleaseDate || '');
    }
  }, [state]);

  const linkedBoeId = state.boe?.boeId || state.shipment.boeId || '';
  const hasLinkedBoe = Boolean(linkedBoeId);
  const isReadOnly = !canWrite || state.shipment.isFrozen;

  const handleSaveFinalCopy = async (e: React.FormEvent) => {
    e.preventDefault();
    setSavingFinal(true);
    try {
      const updated = await shipmentWizardService.saveStepBOEFinalCopy({
        shipmentId: state.shipment.id,
        boeId: linkedBoeId || undefined,
        beNumber: state.boe?.beNumber || undefined,
        beDate: state.boe?.beDate || undefined,
        location: state.boe?.location || undefined,
        finalCopyDate: finalCopyDate.trim(),
        oocDate: oocDate.trim(),
      });
      toast.success('Saved Final BOE Copy & OOC date');
      onStateUpdated(updated);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingFinal(false);
    }
  };

  const handleUploadFinal = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setUploadingFinal(true);
    try {
      const base64 = await readFileAsBase64(file);
      await shipmentWizardService.uploadBOEStageAttachment(
        state.shipment.id,
        'FINAL_COPY',
        file.name,
        base64,
      );
      toast.success(`Uploaded Final BOE copy ${file.name}`);
      await onRefreshState();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setUploadingFinal(false);
    }
  };

  const handleSaveFreight = async (e: React.FormEvent) => {
    e.preventDefault();
    setSavingFl(true);
    try {
      const updated = await shipmentWizardService.saveStepFreightAndDO({
        shipmentId: state.shipment.id,
        freightLinerChargeStatus: flStatus,
        freightLinerPaidDate: flPaidDate.trim(),
        freightLinerNotes: flNotes.trim(),
      });
      toast.success('Updated Freight & Liner charges status');
      onStateUpdated(updated);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingFl(false);
    }
  };

  const handleSaveDo = async (e: React.FormEvent) => {
    e.preventDefault();
    setSavingDo(true);
    try {
      const updated = await shipmentWizardService.saveStepFreightAndDO({
        shipmentId: state.shipment.id,
        doStatus,
        doNumber: doNumber.trim(),
        doReleaseDate: doReleaseDate.trim(),
      });
      toast.success('Updated Delivery Order (DO) status');
      onStateUpdated(updated);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingDo(false);
    }
  };

  return (
    <div className="grid grid-cols-1 gap-4 lg:grid-cols-2" data-step-slot="boe_final_copy">
      <Card>
        <CardHeader className="pb-3">
          <CardTitle className="flex items-center gap-2 text-base">
            <FileCheck2 className="h-4 w-4 text-primary" />
            Final BOE Copy &amp; OOC Date
          </CardTitle>
          <CardDescription>
            Promotes linked BOE to Final Copy and syncs Out of Charge date to shipment.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <form onSubmit={(e) => void handleSaveFinalCopy(e)} className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="space-y-1">
              <Label htmlFor="wiz-final-copyDate">Final Copy Date</Label>
              <Input
                id="wiz-final-copyDate"
                type="date"
                value={finalCopyDate}
                disabled={!hasLinkedBoe || isReadOnly || savingFinal}
                onChange={(e) => setFinalCopyDate(e.target.value)}
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor="wiz-final-oocDate">OOC Date</Label>
              <Input
                id="wiz-final-oocDate"
                type="date"
                value={oocDate}
                disabled={!hasLinkedBoe || isReadOnly || savingFinal}
                onChange={(e) => setOocDate(e.target.value)}
              />
            </div>

            <div className="flex justify-end sm:col-span-2">
              <Button type="submit" size="sm" disabled={!hasLinkedBoe || isReadOnly || savingFinal}>
                <Save className="h-3.5 w-3.5" />
                <span>{savingFinal ? 'Saving...' : 'Save Final BOE & OOC'}</span>
              </Button>
            </div>
          </form>

          <div className="space-y-2 border-t border-border pt-3">
            <Label htmlFor="wiz-boe-final-upload" className="flex items-center gap-1.5 text-xs font-medium">
              <Upload className="h-3.5 w-3.5 text-muted-foreground" />
              Upload Final BOE Copy
            </Label>
            <Input
              id="wiz-boe-final-upload"
              type="file"
              disabled={!hasLinkedBoe || isReadOnly || uploadingFinal}
              onChange={(e) => void handleUploadFinal(e)}
              className="text-xs"
            />
            {!hasLinkedBoe && (
              <p className="text-[11px] text-muted-foreground">
                Link a Bill of Entry in Step 3 (BOE First Copy) before saving Final Copy or uploading documents.
              </p>
            )}
            <AttachmentList attachments={state.boeAttachments} category="FINAL_COPY" />
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="pb-3">
          <div className="flex items-center justify-between gap-2">
            <div>
              <CardTitle className="flex items-center gap-2 text-base">
                <Calculator className="h-4 w-4 text-primary" />
                BOE Duty Calculation
              </CardTitle>
              <CardDescription>
                Item-wise BCD/SWS/IGST assessment &amp; exchange rate via BOE Entry.
              </CardDescription>
            </div>
            <Badge variant={state.boe?.hasCalculation ? 'success' : 'outline'}>
              {state.boe?.hasCalculation ? state.boe.calculationStatus || 'Saved' : 'Not Calculated'}
            </Badge>
          </div>
        </CardHeader>
        <CardContent className="space-y-3 text-xs">
          <div className="grid grid-cols-2 gap-2 rounded-md border border-border bg-muted/20 p-3">
            <div>
              <span className="block text-muted-foreground">Exchange Rate</span>
              <span className="font-mono font-semibold">
                {(state.boe?.exchangeRate ?? 0).toFixed(2)}
              </span>
            </div>
            <div>
              <span className="block text-muted-foreground">Freight Cost</span>
              <span className="font-mono font-medium">{formatInr(state.boe?.freightCost ?? 0)}</span>
            </div>
            <div>
              <span className="block text-muted-foreground">EXW Cost</span>
              <span className="font-mono font-medium">{formatInr(state.boe?.exwCost ?? 0)}</span>
            </div>
            <div>
              <span className="block text-muted-foreground">Interest</span>
              <span className="font-mono font-medium">{formatInr(state.boe?.interest ?? 0)}</span>
            </div>
            <div>
              <span className="block text-muted-foreground">Assessable Total</span>
              <span className="font-mono font-semibold">
                {formatInr(state.boe?.assessableTotal ?? 0)}
              </span>
            </div>
            <div>
              <span className="block text-muted-foreground">Customs Duty Total</span>
              <span className="font-mono font-semibold text-primary">
                {formatInr(state.boe?.customsDutyTotal ?? 0)}
              </span>
            </div>
          </div>

          <Button size="sm" variant="outline" asChild className="w-full">
            <Link to={`/boe-entry?shipmentId=${encodeURIComponent(state.shipment.id)}`}>
              <ExternalLink className="h-3.5 w-3.5" />
              <span>Open BOE Duty Calculation</span>
            </Link>
          </Button>
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="pb-3">
          <CardTitle className="flex items-center gap-2 text-base">
            <Ship className="h-4 w-4 text-primary" />
            Freight &amp; Liner Charges
          </CardTitle>
          <CardDescription>
            Operational clearance status (independent of Step 6 Expense Invoices).
          </CardDescription>
        </CardHeader>
        <CardContent>
          <form onSubmit={(e) => void handleSaveFreight(e)} className="space-y-3">
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="space-y-1">
                <Label htmlFor="wiz-fl-status">Freight &amp; Liner Status</Label>
                <NativeSelect
                  id="wiz-fl-status"
                  value={flStatus}
                  disabled={isReadOnly || savingFl}
                  onChange={(e) => setFlStatus(e.target.value)}
                >
                  <option value="PENDING">PENDING</option>
                  <option value="PAID">PAID</option>
                  <option value="NOT_REQUIRED">NOT_REQUIRED</option>
                </NativeSelect>
              </div>
              <div className="space-y-1">
                <Label htmlFor="wiz-fl-paidDate">Paid Date</Label>
                <Input
                  id="wiz-fl-paidDate"
                  type="date"
                  value={flPaidDate}
                  disabled={isReadOnly || savingFl}
                  onChange={(e) => setFlPaidDate(e.target.value)}
                />
              </div>
            </div>
            <div className="space-y-1">
              <Label htmlFor="wiz-fl-notes">Freight &amp; Liner Notes</Label>
              <Textarea
                id="wiz-fl-notes"
                rows={2}
                value={flNotes}
                disabled={isReadOnly || savingFl}
                onChange={(e) => setFlNotes(e.target.value)}
                placeholder="Liner invoice or payment remarks..."
              />
            </div>
            <div className="flex justify-end">
              <Button type="submit" size="sm" disabled={isReadOnly || savingFl}>
                <Save className="h-3.5 w-3.5" />
                <span>{savingFl ? 'Saving...' : 'Save Freight & Liner'}</span>
              </Button>
            </div>
          </form>
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="pb-3">
          <div className="flex items-center justify-between gap-2">
            <div>
              <CardTitle className="flex items-center gap-2 text-base">
                <Truck className="h-4 w-4 text-primary" />
                Delivery Order (DO)
              </CardTitle>
              <CardDescription>
                Shipping line DO hold / release tracking.
              </CardDescription>
            </div>
            <Badge variant={doStatus === 'HOLD_CHARGES' ? 'destructive' : doStatus === 'RELEASED' ? 'success' : 'outline'}>
              {doStatus}
            </Badge>
          </div>
        </CardHeader>
        <CardContent>
          <form onSubmit={(e) => void handleSaveDo(e)} className="space-y-3">
            <div className="space-y-1">
              <Label htmlFor="wiz-do-status">DO Status</Label>
              <NativeSelect
                id="wiz-do-status"
                value={doStatus}
                disabled={isReadOnly || savingDo}
                onChange={(e) => setDoStatus(e.target.value)}
              >
                <option value="PENDING">PENDING</option>
                <option value="HOLD_CHARGES">HOLD_CHARGES</option>
                <option value="RELEASED">RELEASED</option>
                <option value="NOT_REQUIRED">NOT_REQUIRED</option>
              </NativeSelect>
            </div>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="space-y-1">
                <Label htmlFor="wiz-do-number">DO Number</Label>
                <Input
                  id="wiz-do-number"
                  value={doNumber}
                  disabled={isReadOnly || savingDo}
                  onChange={(e) => setDoNumber(e.target.value)}
                  placeholder="e.g. DO-2026-884"
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor="wiz-do-releaseDate">DO Release Date</Label>
                <Input
                  id="wiz-do-releaseDate"
                  type="date"
                  value={doReleaseDate}
                  disabled={isReadOnly || savingDo}
                  onChange={(e) => setDoReleaseDate(e.target.value)}
                />
              </div>
            </div>
            <div className="flex justify-end">
              <Button type="submit" size="sm" disabled={isReadOnly || savingDo}>
                <Save className="h-3.5 w-3.5" />
                <span>{savingDo ? 'Saving...' : 'Save Delivery Order'}</span>
              </Button>
            </div>
          </form>
        </CardContent>
      </Card>
    </div>
  );
}
