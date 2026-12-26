import {Formatter} from 'react-timeago';
import {makeIntlFormatter} from 'react-timeago/defaultFormatter';

const longFormatter = makeIntlFormatter({style: 'long', locale: 'en'});

const longMinutesFormatter: Formatter = (value, unit, ...rest) =>
    unit === 'second' ? longFormatter(1, 'minute', ...rest) : longFormatter(value, unit, ...rest);

// The Swedish locale formats dates as YYYY-MM-DD HH:mm:ss.
const absoluteFormatter: Formatter = (_value, _unit, _suffix, epochMilliseconds) =>
    new Date(epochMilliseconds).toLocaleString('sv');

export const TimeAgoFormatter = {
    long: longFormatter,
    narrow: makeIntlFormatter({style: 'narrow', locale: 'en'}),
    longMinutes: longMinutesFormatter,
    absolute: absoluteFormatter,
} as const satisfies Record<string, Formatter>;

export const formatDate = (date: string): string => date.slice(0, 10);
