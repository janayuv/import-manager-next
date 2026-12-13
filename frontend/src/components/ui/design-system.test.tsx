import { fireEvent, render, screen } from '@testing-library/react';
import { Inbox, Ship } from 'lucide-react';
import { describe, expect, it, vi } from 'vitest';
import { Badge } from '@/components/ui/badge';
import { AppIcon, ICON_STROKE_WIDTH } from '@/components/ui/icon';
import { NativeSelect } from '@/components/ui/native-select';
import { PageHeader } from '@/components/ui/page-header';
import { EmptyState, ErrorState, LoadingState, StatusBanner } from '@/components/ui/state-view';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';

describe('Design System Primitives', () => {
  it('renders Badge as a span with semantic variants so it is valid inside paragraphs', () => {
    render(
      <p>
        Status: <Badge variant="success">Healthy</Badge>{' '}
        <Badge variant="warning">Pending</Badge>{' '}
        <Badge variant="info">Syncing</Badge>{' '}
        <Badge variant="destructive">Failed</Badge>
      </p>,
    );

    const healthy = screen.getByText('Healthy');
    expect(healthy.tagName).toBe('SPAN');
    expect(healthy.className).toContain('bg-success-subtle');
    expect(screen.getByText('Pending').className).toContain('bg-warning-subtle');
    expect(screen.getByText('Syncing').className).toContain('bg-info-subtle');
    expect(screen.getByText('Failed').className).toContain('bg-destructive-subtle');
  });

  it('renders PageHeader with hierarchy classes and action slot', () => {
    render(
      <PageHeader
        title="Shipments Registry"
        description="Track active import consignments."
        badge={<Badge variant="outline">Active</Badge>}
        actions={<button type="button">New Shipment</button>}
      />,
    );

    const heading = screen.getByRole('heading', { name: 'Shipments Registry' });
    expect(heading.className).toContain('ui-page-title');
    expect(screen.getByText('Track active import consignments.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'New Shipment' })).toBeInTheDocument();
  });

  it('renders LoadingState, EmptyState, StatusBanner, and ErrorState with retry', () => {
    const onRetry = vi.fn();
    render(
      <div>
        <LoadingState label="Loading shipments..." />
        <EmptyState
          icon={Inbox}
          title="No records found"
          description="Try adjusting filters."
        />
        <StatusBanner variant="info" title="Heads up" description="Backup verified." />
        <ErrorState title="Query Failed" message="Network timeout" onRetry={onRetry} />
      </div>,
    );

    const statusRegions = screen.getAllByRole('status');
    expect(statusRegions).toHaveLength(2);
    expect(statusRegions[0]).toHaveTextContent('Loading shipments...');
    expect(statusRegions[1]).toHaveTextContent('Backup verified.');
    expect(screen.getByText('No records found')).toBeInTheDocument();
    expect(screen.getByRole('alert')).toHaveTextContent('Query Failed');

    fireEvent.click(screen.getByRole('button', { name: /Try Again/i }));
    expect(onRetry).toHaveBeenCalledTimes(1);
  });

  it('renders NativeSelect and AppIcon with standardized stroke width', () => {
    const { container } = render(
      <div>
        <NativeSelect aria-label="Status filter" defaultValue="all">
          <option value="all">All</option>
          <option value="active">Active</option>
        </NativeSelect>
        <AppIcon icon={Ship} size="md" />
      </div>,
    );

    const select = screen.getByRole('combobox', { name: 'Status filter' });
    expect(select.className).toContain('ui-touch-target');

    const svg = container.querySelector('svg');
    expect(svg).not.toBeNull();
    expect(svg).toHaveAttribute('stroke-width', String(ICON_STROKE_WIDTH));
  });

  it('marks only explicit stickyActions TableHead headers with data-actions-col', () => {
    render(
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Action</TableHead>
            <TableHead>Actions</TableHead>
            <TableHead stickyActions>Manage</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow>
            <TableCell>UPDATE</TableCell>
            <TableCell>Summary</TableCell>
            <TableCell>Edit</TableCell>
          </TableRow>
        </TableBody>
      </Table>,
    );

    expect(screen.getByRole('columnheader', { name: 'Action' })).not.toHaveAttribute('data-actions-col');
    expect(screen.getByRole('columnheader', { name: 'Actions' })).not.toHaveAttribute('data-actions-col');
    expect(screen.getByRole('columnheader', { name: 'Manage' })).toHaveAttribute('data-actions-col', 'true');
  });
});
