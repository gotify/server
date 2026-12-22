import {TextField, TextFieldProps} from '@mui/material';
import React from 'react';

export interface NumberFieldProps {
    value: number;
    /** Called with NaN when the input isn't a valid number. */
    onChange: (value: number) => void;
}

export const NumberField = ({
    value,
    onChange,
    ...props
}: NumberFieldProps & Omit<TextFieldProps, 'value' | 'onChange'>) => {
    const [stringValue, setStringValue] = React.useState<string>(value.toString());
    const [error, setError] = React.useState('');

    return (
        <TextField
            value={stringValue}
            type="number"
            helperText={error}
            error={error !== ''}
            onChange={(event) => {
                setStringValue(event.target.value);
                const i = parseInt(event.target.value, 10);
                onChange(i);
                setError(Number.isNaN(i) ? 'Invalid number' : '');
            }}
            {...props}
        />
    );
};
