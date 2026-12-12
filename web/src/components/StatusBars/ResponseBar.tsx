import React from "react";

import StatusBar from "./StatusBar";


interface ResponseBarProps {
    successText: string;
    response: Response | Promise<Response> | null;
}

export default function ResponseBar(props: ResponseBarProps) {
    const {
        successText,
        response,
    } = props;

    const [open, setOpen] = React.useState(false);
    const [success, setSuccess] = React.useState(false);
    const text = React.useRef("");

    async function handleSuccess() {
        if(response != null){
            try {
                const res = await response;
                if (res.ok && successText !== null) {
                    setSuccess(true);
                    text.current = successText;
                } else {
                    const data = await res.json();
                    setSuccess(false);
                    text.current = data.detail.message;
                }
            } catch (error) {
                setSuccess(false);
                text.current = `An error occurred while FETCHing: ${(error as Error).message}`;
            }
            setOpen(true);
        }
    };

    React.useEffect(() => {
        handleSuccess();
    }, [response]);

    return(
        <StatusBar
            open={open}
            success={success}
            text={text.current}
            onClose={() => {setOpen(false);}}
        />
    );
}
