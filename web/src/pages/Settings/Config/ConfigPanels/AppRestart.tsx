import React from "react";
import "../Config.scss";
import ConfigPanel from "./ConfigTemplates/ConfigPanel";
import Button from "@mui/material/Button/Button";
import ConfigModal from "./ConfigTemplates/ConfigModal";
import ResponseBar from "@/components/StatusBars/ResponseBar";

export default function AppRestart() {
    const [modalOpen, setModalOpen] = React.useState(false);
    const [loading, setLoading] = React.useState(false);
    const [response, setResponse] = React.useState<Response | null>(null);

    async function restartApp(){
        setLoading(true);
        const resp = await fetch("/api/restart", { method: "POST" });
        setResponse(resp);
        setLoading(false);
    }

    return(
        <>
            <ConfigPanel
                title={"Restart AmpliPi"}
                subheader={"Restarts only AmpliPi, not the whole unit"}
                loading={loading}
            >
                <Button onClick={() => {setModalOpen(true);}}>Restart AmpliPi</Button>
            </ConfigPanel>

            <ConfigModal
                body={"This restarts the AmpliPi software, during which it will not be able to play audio for a minute or two."}
                onApply={() => {restartApp();}}
                open={modalOpen}
                setOpen={setModalOpen}
            />
            <ResponseBar
                successText={"AmpliPi is restarting!"}
                response={response}
            />
        </>
    );
}
