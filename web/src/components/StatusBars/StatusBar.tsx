import React from "react";
import "./StatusBars.scss";
import Snackbar, { SnackbarOrigin } from "@mui/material/Snackbar";

import Alert from "@mui/material/Alert";

interface StatusBarProps {
    open: boolean;
    success?: boolean;
    text: string;
    onClose: () => void;
    autoHideDuration?: number;
    anchorOrigin?: SnackbarOrigin;
}

export default function StatusBar(props: StatusBarProps) {
    const {
        open,
        success = false,
        text,
        onClose,
        anchorOrigin = {vertical: "bottom", horizontal: "left"},
        autoHideDuration = 3000,
    } = props;

    const [closedText, setClosedText] = React.useState(""); // If a user has closed a given message, don't show it again until another message tries to appear

    return(
        <Snackbar
            className="snackbar"
            autoHideDuration={autoHideDuration != 0 ? autoHideDuration : 999999999999999}
            anchorOrigin={anchorOrigin}
            open={open && closedText != text}
            onClose={() => {onClose(); setClosedText(text);}}
        >
            <Alert // Cannot be AlertBar due to React rendering throwing errors despite it being the same thing
                onClose={() => {onClose(); setClosedText(text);}}
                severity={success ? "success" : "error"}
                variant="filled"
                style={{width: "100%"}}
            >
                {text}
            </Alert>
        </Snackbar>
    );
}
