-- Installed only in the throwaway database. The service image is unmodified.
-- Sequences are outside rollback, so the test can count failed attempts too.
CREATE SEQUENCE test_submit;
CREATE SEQUENCE test_before;
CREATE SEQUENCE test_after;
CREATE SEQUENCE test_delete;
GRANT USAGE ON SEQUENCE test_submit,test_before,test_after,test_delete TO app;

CREATE FUNCTION test_receipt_barrier() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE sku text := convert_from(NEW.data,'UTF8')::jsonb->>'sku';
BEGIN
    -- The non-idempotent increase to hatch_sales has already run, inside the same transaction.
    IF sku = 'stop-before' AND nextval('test_before') = 1 THEN
        PERFORM pg_sleep(70);
    ELSIF sku = 'stop-after' THEN
        PERFORM nextval('test_after');
    ELSIF starts_with(sku,'sample-kill-') THEN
        PERFORM pg_sleep(3);
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER test_receipt BEFORE INSERT ON hatch_receipts FOR EACH ROW EXECUTE FUNCTION test_receipt_barrier();

CREATE FUNCTION test_queue_barrier() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.topic = 'orders.priced' AND convert_from(NEW.payload,'UTF8')::jsonb->>'sku' = 'stop-publish'
           AND nextval('test_submit') = 1 THEN
            PERFORM pg_sleep(70);
        END IF;
        RETURN NEW;
    END IF;
    -- The worker's transaction has committed. Stop PostgreSQL before it can delete the input.
    IF OLD.topic = 'orders.priced' AND convert_from(OLD.payload,'UTF8')::jsonb->>'sku' = 'stop-after'
       AND nextval('test_delete') = 1 THEN
        PERFORM pg_sleep(70);
    END IF;
    RETURN OLD;
END $$;
CREATE TRIGGER test_queue BEFORE INSERT OR DELETE ON protoflow.messages
    FOR EACH ROW EXECUTE FUNCTION test_queue_barrier();
