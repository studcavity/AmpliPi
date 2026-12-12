import React from "react";
import Divider from "@mui/material/Divider/Divider";
import CircularProgress from "@mui/material/CircularProgress/CircularProgress";

interface ConfigPanelProps {
    title: string;
    subheader: string;
    children: React.ReactNode;
    loading: boolean;
}

export default function ConfigPanel(props: ConfigPanelProps) {
    const {
        title,
        subheader,
        children,
        loading,
    } = props;

    return(
        <>
            <div>
                {title}
                <div className="config-desc">
                    {subheader}
                </div>
                    {loading && <CircularProgress />}
                    {!loading && children}
            </div>
            <Divider />
        </>
    )
}
