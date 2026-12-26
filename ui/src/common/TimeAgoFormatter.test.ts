import {expect, it} from 'vitest';
import {makeIntlFormatter} from 'react-timeago/defaultFormatter';
import {TimeAgoFormatter} from './TimeAgoFormatter';

it('formats the absolute time in the local timezone', () => {
    const date = new Date(2026, 0, 2, 15, 4, 5);
    const formatted = TimeAgoFormatter.absolute(
        1,
        'day',
        'ago',
        date.getTime(),
        makeIntlFormatter({}),
        Date.now
    );
    expect(formatted).toBe('2026-01-02 15:04:05');
});
