import React from "react";
import Modal from "@/components/Modal/Modal";
import Card from "@/components/Card/Card";
import "./ModalCard.scss";
import CustomMarquee from "../CustomMarquee/CustomMarquee";
import Grid from "@mui/material/Grid/Grid";
import Button from "@mui/material/Button/Button";

interface ModalCardProps {
    header?: string;
    children: React.ReactNode;
    footer?: React.ReactNode;
    onClose: () => void;
    buttons?: [string, () => void][];
}

const ModalCard = ({
    header,
    children,
    footer,
    onClose,
    buttons = [],
}: ModalCardProps) => {
    React.useEffect(() => {
        const handleKeyDown = (event: KeyboardEvent) => {
            if(event.key === "Escape") {
                onClose();
            }
        };

        window.addEventListener("keydown", handleKeyDown);

        return () => {window.removeEventListener("keydown", handleKeyDown);};
    }, []);

    const footerContent = buttons.map(([text, onClick], index) => {
        return(
            <Grid item key={index}>
                <Button onClick={onClick}>{text}</Button>
            </Grid>
        );
    });

    const headerRef = React.useRef<HTMLDivElement>(null);
    return (
        <Modal className="modal" onClose={onClose}>
            <Card className="modal-card">
                <div className="modal-header" ref={headerRef}>
                    <CustomMarquee containerRef={headerRef}>{header}</CustomMarquee>
                </div>
                <div className="modal-body pill-scrollbar">{children}</div>
                <div className="modal-footer">
                    {footer}
                </div>
                <Grid
                    container
                    spacing={"auto"}
                    columns={buttons.length}
                    direction={"row"}
                    sx={{
                        padding: "5px",
                        justifyContent: "space-around",
                    }}
                >
                    {footerContent}
                </Grid>
            </Card>
        </Modal>
    );
};
export default ModalCard;
