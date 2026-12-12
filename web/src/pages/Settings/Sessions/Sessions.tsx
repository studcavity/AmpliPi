import React from "react";
import PageHeader from "@/components/PageHeader/PageHeader";

interface SessionsProps {
    onClose: () => void;
}

const Sessions = ({ onClose }: SessionsProps) => {
    return (
        <>
            <PageHeader title="Sessions" onClose={onClose} />
        </>
    );
};

export default Sessions;
