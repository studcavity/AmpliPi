import React from "react";
import "./StatusBars.scss";

import Alert from "@mui/material/Alert";
import type { Severity } from "@/types";

interface AlertBarProps {
    open: boolean;
    severity?: Severity;
    text: string;
    onClose: () => void;
    renderAnimationState?: number;
}

export default function AlertBar(props: AlertBarProps) {
    const {
        open,
        severity = "error",
        text,
        onClose,
        renderAnimationState = 1,
    } = props;

    const alertRef = React.useRef<HTMLDivElement>(null);

    React.useEffect(() => {
        if(alertRef.current != null){
            const alertComp = alertRef.current;
            alertComp.classList.remove("error");
            if(severity == "error"){
                alertComp.offsetWidth;
                alertComp.classList.add("error");
            }
        }
    }, [severity, renderAnimationState]);

    const [closedText, setClosedText] = React.useState(""); // If a user has closed a given message, don't show it again until another message tries to appear

    if(open && text != closedText){
        return(
            <Alert
                ref={alertRef}
                onClose={() => {onClose(); setClosedText(text);}}
                severity={severity}
                variant="filled"
                style={{width: "100%",}}
            >
                {text}
            </Alert>
        );
    }
}
