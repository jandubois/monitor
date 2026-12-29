import { describe, it, expect } from 'vitest';
import { render, screen } from '@testing-library/react';
import { ProbeMessage } from './ProbeMessage';

describe('ProbeMessage', () => {
  it('drops HTML that can run scripts', () => {
    const { container } = render(
      <ProbeMessage message={'Fix <iframe srcdoc="<script>parent.stolen = 1</script>"></iframe> <a href="javascript:alert(1)">it</a>'} />
    );
    expect(container.querySelector('iframe')).toBeNull();
    expect(screen.getByText('it')).not.toHaveAttribute('href');
  });

  it('keeps harmless HTML and opens links in a new tab', () => {
    render(<ProbeMessage message={'<details><summary>More</summary>\n\n[PR](https://example.com/1)\n\n</details>'} />);
    expect(screen.getByText('More').tagName).toBe('SUMMARY');
    expect(screen.getByRole('link', { name: 'PR', hidden: true })).toHaveAttribute('target', '_blank');
  });
});
