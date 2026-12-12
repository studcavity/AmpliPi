import React from "react";
import "./Modal.scss";
import StopProp from "@/components/StopProp/StopProp";

interface ModalProps {
    children?: React.ReactNode;
    className?: string;
    onClose: () => void;
}

const Modal = ({ children, className = "", onClose }: ModalProps) => {
    const [mouseDownOutside, setMouseDownOutside] = React.useState(false);
    return (
        <div
            className={`modal_container ${className}`}
            onMouseDown={(e) => {
                if (e.target === e.currentTarget) {
                    setMouseDownOutside(true);
                } else {
                    setMouseDownOutside(false);
                }
            }}
            onMouseUp={(e) => {
                if (mouseDownOutside && e.target === e.currentTarget) {
                    onClose();
                }
            }}
        >
            <StopProp>{children}</StopProp>
        </div>
    );
};
export default Modal;
