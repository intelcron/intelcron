import { checkSyntax, estimateMonthlyCost, estimateRunCost, formatQuota } from './test-search';

describe('mock quota estimates and syntax check', () => {
  it('checks basic syntax', () => {
    expect(checkSyntax('  ')).toBe('Enter a query.');
    expect(checkSyntax('http.title:"Danfoss')).toContain('unbalanced double quote');
    expect(checkSyntax('(a OR b')).toContain('unbalanced parenthesis');
    expect(checkSyntax('http.title:"Danfoss" (country:NL)')).toBeNull();
  });

  it('estimates quota per Run and per month in the Connector unit', () => {
    expect(formatQuota(estimateRunCost('shodan'))).toBe('1 query credit');
    expect(formatQuota(estimateRunCost('virustotal'))).toBe('1 API request');
    const daily = estimateMonthlyCost('censys', 'Daily');
    expect(daily.runsPerMonth).toBe(30);
    expect(formatQuota(daily)).toBe('30 query credits');
    expect(estimateMonthlyCost('shodan', 'Every 30 minutes').amount).toBe(1440);
  });
});
